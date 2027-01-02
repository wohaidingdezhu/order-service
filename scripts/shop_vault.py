"""拾物商店的加密快照。独立于 Web API，浏览器和应用容器都不需要备份凭证。"""
from datetime import datetime, timezone
import fcntl
import filecmp
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile

import shop_db as db
from shop_db import check

# restic 0.20.0。锁定多平台镜像，避免不同机器使用不同版本的仓库工具。
IMAGE = "restic/restic@sha256:93999df80d4ac6cb148e82d2ef1fe6a81996f17ff535e772723538211b31555a"
HOME = Path(".local/vault")
FILE = "orders.dump"
HOST = "shiwu-shop"


def private(path):
    check(path.is_file() and not path.is_symlink() and path.stat().st_mode & 0o077 == 0,
          f"请检查 {path} 是否存在并设为 600，禁止使用符号链接")


def snapshot_id(value):
    # 不接受 latest 或短前缀。其他主机在此期间上传新版本也不会改变本次恢复目标。
    check(isinstance(value, str) and re.fullmatch("[a-f0-9]{64}", value),
          "需要完整快照编号，请从 shop-vault-list 复制 64 位 SNAPSHOT")
    return value


def s3_settings(path):
    private(path)
    cfg = json.loads(path.read_text())
    check(isinstance(cfg, dict) and set(cfg) <= {"repository", "access_key", "secret_key", "region", "session_token"}
          and all(isinstance(v, str) and v and not any(c.isspace() for c in v) for v in cfg.values()),
          "S3 配置格式错误")
    # 只接受专用前缀，不允许 URL 中夹带密钥、查询参数、明文 HTTP 或额外的 restic 选项。
    repo = cfg.get("repository", "")
    check(re.fullmatch(r"s3:https://[A-Za-z0-9.-]+(:[0-9]+)?/[a-z0-9.-]+(/[a-zA-Z0-9._-]+)+", repo)
          and not {".", ".."}.intersection(repo.split("/")), "请指定 HTTPS 端点、私有桶和独立目录")
    check("access_key" in cfg and "secret_key" in cfg, "缺少 S3 凭证")
    env = {"AWS_ACCESS_KEY_ID": cfg["access_key"], "AWS_SECRET_ACCESS_KEY": cfg["secret_key"]}
    if "region" in cfg:
        env["AWS_DEFAULT_REGION"] = cfg["region"]
    if "session_token" in cfg:
        env["AWS_SESSION_TOKEN"] = cfg["session_token"]
    return repo, env


class Vault:
    def __init__(self, home, mode):
        check(mode in {"local", "s3"}, "VAULT 仅支持 local 和 s3")
        self.password = home / (mode + ".password")
        self.env = {}
        self.mounts = []
        if mode == "local":
            self.network = "none"
            root = home / "repository"
            root.mkdir(exist_ok=True, mode=0o700)
            self.mounts = ["--mount", f"type=bind,source={root.resolve()},target=/repo"]
            self.repo = "/repo"
        else:
            self.network = "bridge"
            self.repo, self.env = s3_settings(home / "s3.json")

    def run(self, *args, src=None, dst=None):
        private(self.password)
        # 通过只读挂载传入仓库密码，S3 凭证只传环境变量名。绝不挂载项目根目录或订单库。
        env = os.environ.copy()
        env.update(self.env)
        flags = [part for key in self.env for part in ("-e", key)]
        cmd = ["run", "--rm", "-i", "--network", self.network, "--user", f"{os.getuid()}:{os.getgid()}",
               "--mount", f"type=bind,source={self.password.resolve()},target=/password,readonly",
               *self.mounts, *flags, IMAGE, "--no-cache", "--password-file", "/password", "-r", self.repo, *args]
        try:
            return db.docker(*cmd, env=env, stdin=src or subprocess.DEVNULL,
                             stdout=dst or subprocess.PIPE, stderr=subprocess.PIPE)
        except subprocess.CalledProcessError as err:
            # 不将云端响应、配置内容或原始命令打印到日志。
            if err.returncode == 125:
                raise RuntimeError("Docker 无法启动备份工具，请检查镜像、网络和项目目录挂载") from None
            raise RuntimeError(f"restic {args[0]} 失败（退出码 {err.returncode}），请检查仓库、密码、权限和网络") from None

    def init(self):
        if not self.password.exists():
            with self.password.open("x") as out:
                out.write(secrets.token_urlsafe(36) + "\n")
        self.run("init")
        print("已初始化。请将仓库密码单独保存在安全位置", self.password)

    def snapshots(self):
        rows = json.loads(self.run("snapshots", "--host", HOST, "--json"))
        return [(row["time"], snapshot_id(row["id"])) for row in rows]

    def upload(self, archive):
        # pg_dump 成功且目录检查通过后才读入 restic，防止把中途断开的管道当成完整快照。
        with archive.open("rb") as src:
            lines = self.run("backup", "--stdin", "--stdin-filename", FILE, "--host", HOST, "--json", src=src)
        summary = json.loads(lines.splitlines()[-1])
        return snapshot_id(summary.get("snapshot_id"))

    def download(self, ident, path):
        with path.open("xb") as out:
            self.run("dump", snapshot_id(ident), "/" + FILE, dst=out)
            out.flush()
            os.fsync(out.fileno())


def verify(vault, ident, tmp, original=None):
    path = tmp / "retrieved.dump"
    vault.download(ident, path)
    if original is not None:
        check(filecmp.cmp(original, path, shallow=False), "下载与原始归档不一致，拒绝恢复")
    with db.isolated() as target:
        db.validate_archive(target, path)
        db.restore(target, path)
    return path


def record_verified(home, mode, ident):
    # 仅在下载比对与数据库恢复均通过后原子替换上次成功记录，失败不会刷新时间。
    stamp = datetime.now(timezone.utc).isoformat(timespec="seconds")
    receipt = home / (mode + ".verified")
    partial = receipt.with_suffix(".partial")
    partial.write_text(stamp + " " + snapshot_id(ident) + "\n")
    partial.replace(receipt)


def report(home):
    for mode, label in [("local", "本机"), ("s3", "S3")]:
        path = home / (mode + ".verified")
        if not path.is_file():
            print(label + "加密备份 · 本机暂无成功记录")
            continue
        try:
            stamp, ident = path.read_text().split()
            date = datetime.fromisoformat(stamp).astimezone().strftime("%Y-%m-%d %H:%M:%S %Z")
            print(label + "上次备份并验证恢复", date, snapshot_id(ident)[:12])
        except (ValueError, OSError, RuntimeError):
            print(label + "验证记录异常，请检查快照")


def main():
    os.umask(0o077)
    HOME.mkdir(mode=0o700, parents=True, exist_ok=True)
    if sys.argv[1] == "status":
        return report(HOME)
    mode = os.environ.get("VAULT", "local")
    vault = Vault(HOME, mode)
    command = sys.argv[1]
    print("目标", "本机加密仓库" if mode == "local" else "已配置的 S3 仓库", flush=True)
    with (HOME / "vault.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if command == "init":
            vault.init()
        elif command == "list":
            for date, ident in vault.snapshots():
                print(date, ident)
        elif command in {"backup", "fetch"}:
            # 暂存区与最终输出在同一目录。仅完整恢复通过后才允许取出明文，失败自动清理。
            db.BACKUPS.mkdir(mode=0o700, exist_ok=True)
            with tempfile.TemporaryDirectory(dir=db.BACKUPS) as directory:
                tmp = Path(directory)
                if command == "backup":
                    # 只在导出时占用商店锁，上传慢也不会阻塞商店启动。
                    with db.shop_lock():
                        archive = db.dump(tmp)
                    ident = vault.upload(archive)
                    print("已写入，等待回读验证", ident, flush=True)
                    verify(vault, ident, tmp, archive)
                    record_verified(HOME, mode, ident)
                    print("归档逐字节一致，隔离恢复通过", ident)
                else:
                    ident = snapshot_id(os.environ.get("SNAPSHOT"))
                    path = verify(vault, ident, tmp)
                    target = db.BACKUPS / f"{ident}-{secrets.token_hex(4)}.dump"
                    os.link(path, target)
                    print("隔离恢复通过，已取回私有归档", target)
        else:
            raise RuntimeError("未知仓库操作")


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, ValueError, subprocess.CalledProcessError) as err:
        sys.exit(str(err) if isinstance(err, RuntimeError) else "操作失败，请检查配置、权限和 Docker 状态")
