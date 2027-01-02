"""后台商店 PostgreSQL 16 的迁移、备份与恢复演练。只操作指定 Compose 项目。"""
import contextlib
import datetime
import fcntl
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import time

DB = "shiwu-monitor-db-1"
API = "shiwu-monitor-api-1"
DATA = "/var/lib/postgresql/data"
VOLUME = "shiwu-shop-pg16"
BACKUPS = Path(".local/pg-backups")
MARKER = Path(".local/shop-volume")
PSQL = ("psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-U", "orders", "-d", "orders")


def docker(*args, **kw):
    return subprocess.run(["docker", *args], check=True, stdout=kw.pop("stdout", subprocess.PIPE),
                          **kw).stdout


def check(ok, message):
    if not ok:
        raise RuntimeError(message)


def storage():
    # 不把 Docker 不可用误判为第一次安装。只读取挂载信息，不打印包含密码的容器配置。
    if DB not in docker("ps", "-a", "--format", "{{.Names}}").decode().splitlines():
        return "absent"
    fields = '{{json .HostConfig.Tmpfs}}\n{{json .Mounts}}\n{{.State.Running}}'
    tmpfs, mounts, running = docker("inspect", "-f", fields, DB).decode().splitlines()
    if DATA in (json.loads(tmpfs) or {}):
        check(running == "true", "旧内存库已停止，先核查备份，不自动初始化空库")
        return "legacy"
    check(any(m["Destination"] == DATA and m.get("Name") == VOLUME for m in json.loads(mounts)),
          "发现未知数据库挂载，已停止切换")
    return "persistent"


def validate_archive(container, archive):
    with archive.open("rb") as src:
        listing = docker("exec", "-i", container, "pg_restore", "--list", stdin=src)
    for table in ("orders", "checkouts", "agent_runs", "inventory_log", "order_outbox"):
        check(b"TABLE DATA public " + table.encode() + b" " in listing, "备份目录缺少业务表")


def dump(directory=BACKUPS, container=DB):
    directory.mkdir(exist_ok=True, mode=0o700)
    name = datetime.datetime.utcnow().strftime("%Y%m%dT%H%M%SZ") + "-" + secrets.token_hex(4)
    target = directory / (name + ".dump")
    partial = target.with_suffix(".partial")
    try:
        with partial.open("xb") as out:
            docker("exec", container, "pg_dump", "-Fc", "--no-owner", "--no-acl", "-U", "orders",
                   "-d", "orders", stdout=out)
            out.flush()
            os.fsync(out.fileno())
        validate_archive(container, partial)
        partial.rename(target)
    finally:
        partial.unlink(missing_ok=True)
    if directory == BACKUPS:
        print("已保存私有备份", target, flush=True)
    return target


def fingerprint(container):
    # 按表名和规范化后的行排序，不依赖物理页顺序。序列还要核对 is_called，避免重启后编号冲突。
    # 原始行只通过管道进入本机摘要计算，不打印订单、买家或检查点内容。
    sql = r"""
    BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
    SET LOCAL TIME ZONE 'UTC';
    SELECT CASE WHEN relkind='S' THEN
        format('SELECT %L,last_value,is_called FROM public.%I',relname,relname)
      ELSE
        format('SELECT %L,row_to_json(t)::text FROM public.%I t ORDER BY row_to_json(t)::text COLLATE "C"',relname,relname)
      END
    FROM pg_class WHERE relnamespace='public'::regnamespace AND relkind IN ('r','S')
    ORDER BY relname COLLATE "C"
    \gexec
    COMMIT;
    """
    digest = hashlib.sha256()
    with subprocess.Popen(["docker", "exec", "-i", container, *PSQL], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE) as process:
        process.stdin.write(sql.encode())
        process.stdin.close()
        for block in iter(lambda: process.stdout.read(65536), b""):
            digest.update(block)
        check(process.wait() == 0, "数据核对失败")
    return digest.digest()


@contextlib.contextmanager
def isolated(volume=None):
    # 一次性 PostgreSQL 无外部网络、无端口。演练只用内存盘，正式切换才使用专属卷。
    mount = ["--volume", volume + ":" + DATA] if volume else ["--tmpfs", DATA]
    env = os.environ.copy()
    if volume:
        config = dict(line.split("=", 1) for line in Path(".env").read_text().splitlines()
                      if "=" in line and not line.startswith("#"))
        env.setdefault("POSTGRES_PASSWORD", config["POSTGRES_PASSWORD"])
    else:
        env["POSTGRES_PASSWORD"] = secrets.token_hex(24)
    container = docker("run", "--rm", "-d", "--network", "none", *mount,
                       "-e", "POSTGRES_USER=orders", "-e", "POSTGRES_DB=orders",
                       "-e", "POSTGRES_PASSWORD", "postgres:16", env=env).decode().strip()
    try:
        # 初始化临时进程只监听 Unix socket，等正式 TCP 监听后才能导入。
        for _ in range(90):
            if subprocess.run(["docker", "exec", container, "pg_isready", "-q", "-h",
                               "127.0.0.1", "-U", "orders"]).returncode == 0:
                break
            time.sleep(.5)
        else:
            raise RuntimeError("恢复库未就绪")
        yield container
    finally:
        docker("stop", "-t", "30", container)


def restore(container, path):
    # 不使用 --clean，不向运行中的商店导入。失败时由 PostgreSQL 回滚整个恢复事务。
    with path.open("rb") as src:
        docker("exec", "-i", container, "pg_restore", "--single-transaction", "--exit-on-error",
               "--no-owner", "--no-acl", "-U", "orders", "-d", "orders", stdin=src)
    counts = docker("exec", container, *PSQL, "-c",
                    "SELECT (SELECT count(*) FROM checkouts),(SELECT count(*) FROM agent_runs)")
    print("恢复库订单数和 Agent 任务数", counts.decode().strip(), flush=True)


def volumes():
    return docker("volume", "ls", "--format", "{{.Name}}").decode().splitlines()


def create_volume():
    docker("volume", "create", "--label", "shiwu.owner=shop", VOLUME)


def recover_new(path):
    # 恢复是显式动作。先在无网络的临时库试读，绝不删除或覆盖任何现有卷。
    check(storage() == "absent" and VOLUME not in volumes(),
          "当前已有数据库容器或数据卷，拒绝覆盖。可用 make shop-verify 演练恢复")
    check(path.is_file() and Path(".env").is_file(), "请准备可信备份和本机 .env")
    with isolated() as temp:
        restore(temp, path)
        expected = fingerprint(temp)
    # 断电或磁盘写满时，禁止下一次启动把只初始化了一半的恢复卷当成正常商店。
    MARKER.write_text("restoring\n")
    create_volume()
    with isolated(VOLUME) as new:
        restore(new, path)
        check(fingerprint(new) == expected, "恢复结果不一致，请暂停启动并检查备份")
    MARKER.write_text(VOLUME + "\n")
    print("新卷已恢复，执行 make shop 启动")


def prepare(compose):
    # 先核对最终展开的配置，避免环境变量改变项目名或覆盖挂载，让迁移误操作其他实例。
    cfg = json.loads(docker("compose", *compose, "config", "--format", "json"))
    mount = cfg["services"]["db"].get("volumes", [])
    volume = cfg.get("volumes", {}).get("shop_pg", {})
    check(cfg.get("name") == "shiwu-monitor" and volume.get("external") and volume.get("name") == VOLUME
          and any(m.get("source") == "shop_pg" and m["target"] == DATA for m in mount),
          "数据库项目或挂载配置异常，拒绝切换")
    check(not MARKER.exists() or MARKER.read_text().strip() == VOLUME,
          "上次恢复未完成或卷名不符，请先检查备份与数据卷")
    mode = storage()
    exists = VOLUME in volumes()
    if exists:
        label = docker("volume", "inspect", "-f", '{{index .Labels "shiwu.owner"}}', VOLUME)
        check(label.strip() == b"shop", "同名数据卷来源未知，不自动接管")
    else:
        check(not MARKER.exists() and mode != "persistent", "原数据卷缺失，请先恢复备份，拒绝创建空库")
        create_volume()

    # 先让旧库保持在线。仅在恢复目标已就绪后短暂停写。校验通过前绝不重建旧数据库容器。
    attached = set(docker("ps", "--format", "{{.Names}}", "--filter", "volume=" + VOLUME).decode().splitlines())
    check(not attached - {DB}, "数据卷正在被其他实例使用，拒绝并发挂载")
    paused = False
    try:
        if mode == "legacy":
            with isolated(VOLUME) as target:
                paused = API in docker("ps", "--format", "{{.Names}}").decode().splitlines()
                if paused:
                    docker("stop", "-t", "30", API)
                archive = dump()
                if not exists:
                    restore(target, archive)
                check(fingerprint(DB) == fingerprint(target),
                      "新旧库数据不一致，不覆盖任何一方，保留旧库和备份")
                print("全部业务行与序列核对一致，准备切换", flush=True)
        MARKER.write_text(VOLUME + "\n")
        docker("compose", *compose, "up", "-d", "--wait", stdout=None)
        check(storage() == "persistent", "实际数据库没有挂载目标卷")
    except BaseException:
        if paused and storage() == "legacy":
            docker("start", API)
        raise


@contextlib.contextmanager
def shop_lock():
    os.umask(0o077)
    Path(".local").mkdir(exist_ok=True)
    with Path(".local/shop-db.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        yield


def main():
    with shop_lock():
        command = sys.argv[1]
        if command == "up":
            prepare(sys.argv[2:])
        elif command == "down":
            check(storage() != "legacy", "请先用 make shop 搬迁旧库，再停止服务")
            docker("compose", *sys.argv[2:], "down", stdout=None)
        elif command == "status":
            check(storage() == "persistent", "当前数据库没有挂载商店专属卷")
            settings = docker("exec", DB, *PSQL, "-c",
                              "SHOW fsync; SHOW synchronous_commit; SHOW full_page_writes;")
            check(settings.splitlines() == [b"on"] * 3, "请检查 PostgreSQL WAL 与同步提交设置")
            print("PostgreSQL 持久卷已挂载，事务同步提交已开启")
        elif command == "recover":
            check(os.environ.get("BACKUP"), "请用 BACKUP 指定要恢复的私有备份")
            recover_new(Path(os.environ["BACKUP"]))
        elif command == "backup":
            dump()
        elif command == "verify":
            path = Path(os.environ["BACKUP"]) if os.environ.get("BACKUP") else dump()
            with isolated() as target:
                restore(target, path)
            print("独立恢复演练通过，原库未写入")
        else:
            raise RuntimeError("未知操作")


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as err:
        sys.exit(str(err))
