"""只操作 make observe 的临时商店。生成可展示的相对耗时，不保存原始追踪内容。"""
from concurrent.futures import ThreadPoolExecutor
import json
import os
import re
import secrets
import subprocess
import time
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

API = "http://127.0.0.1:18080"
UI = "http://127.0.0.1:16686"


def check(ok, message):
    if not ok:
        raise RuntimeError(message)


def post(path, token, data, key=None):
    headers = {"Content-Type": "application/json", "Authorization": "Bearer " + token}
    if key:
        headers["Idempotency-Key"] = key
    with urlopen(Request(API + path, json.dumps(data).encode(), headers), timeout=8) as response:
        return json.load(response), response.headers.get("X-Trace-ID")


def read_trace(trace_id):
    check(trace_id and re.fullmatch("[0-9a-f]{32}", trace_id), "服务没有返回追踪标识")
    # 批量导出有延迟，等到根跨度和所有子跨度一起抵达。
    for _ in range(40):
        try:
            with urlopen(UI + "/api/traces/" + trace_id, timeout=3) as r:
                traces = json.load(r)["data"]
            if traces and any(not s["references"] for s in traces[0]["spans"]):
                return sorted(traces[0]["spans"], key=lambda s: s["startTime"])
        except HTTPError as err:
            if err.code != 404:
                raise
        time.sleep(.25)
    raise RuntimeError("Jaeger 未收到完整请求，请检查 OTLP 导出")


# 仅允许以下固定操作出现在公开样本中。丢弃时间戳、追踪编号、主机信息、日志和标签原文。
allowed = {
    "POST /v2/orders", "POST /v2/agent/runs/:id/:command",
    "checkout.admission", "checkout.repository", "agent.load", "agent.plan",
    "agent.tool.inspect_order", "agent.commit.step", "agent.commit.approve",
    "db.acquire", "db.select", "db.select_for_update", "db.insert",
    "db.update", "db.other", "db.batch",
}


def snapshot(spans):
    ids = {s["spanID"]: i for i, s in enumerate(spans)}
    start = spans[0]["startTime"]
    rows = []
    for span in spans:
        name = span["operationName"]
        check(name in allowed, "出现未知操作，停止写入展示数据")
        refs = span["references"]
        parent = ids[refs[0]["spanID"]] if refs else None
        tags = {t["key"]: t["value"] for t in span.get("tags", [])}
        rows.append(dict(name=name, parent=parent, start=span["startTime"]-start,
                         duration=span["duration"], slow=tags.get("db.slow") is True))
    return rows


def main():
    # 限定端口和 Compose 实例，避免在日常开发库制造演示订单。
    port = subprocess.check_output(["docker", "port", "shiwu-monitor-api-1", "18080/tcp"], text=True)
    check(port.strip() == "127.0.0.1:18080", "请先用 make observe 启动本机临时环境")
    login, trace_id = post("/v2/session", os.environ["ALICE_TOKEN"], {})
    check(trace_id is None, "登录请求不应进入采集")
    token = login["access_token"]
    # 通过 PostgreSQL 的阻塞关系确认请求已等锁，再额外保持 80 ms。
    # 用固定 sleep 猜 HTTP 到达时间，机器繁忙时可能提前放锁。连接异常时由数据库超时兜底。
    with ThreadPoolExecutor(max_workers=1) as pool, subprocess.Popen(
            ["docker", "exec", "-i", "shiwu-monitor-db-1", "psql", "-qAtX",
             "-v", "ON_ERROR_STOP=1", "-U", "orders", "-d", "orders"],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as proc:
        def query(sql):
            print(sql, file=proc.stdin, flush=True)
            line = proc.stdout.readline()
            check(line, "锁实验的数据库连接已断开")
            return line.strip()

        stock = query("BEGIN; SET LOCAL idle_in_transaction_session_timeout='6s'; "
                      "SELECT stock FROM products WHERE sku='GO-MUG' FOR UPDATE;")
        check(stock.isdigit() and int(stock) > 0, "临时商店缺少咖啡杯库存")
        future = pool.submit(post, "/v2/orders", token,
                             {"items": [{"sku": "GO-MUG", "quantity": 1}]},
                             "trace-" + secrets.token_hex(12))
        deadline = time.monotonic() + 3
        try:
            while True:
                # 每次直接检查阻塞者。不要在这里输出活动 SQL、连接来源或用户信息。
                query("SELECT pg_stat_clear_snapshot();")
                blocked = query("SELECT EXISTS(SELECT 1 FROM pg_stat_activity "
                                "WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)));")
                if blocked == "t":
                    time.sleep(.08)
                    break
                check(time.monotonic() < deadline and not future.done(), "未观察到库存行锁阻塞")
                time.sleep(.02)
        finally:
            print("ROLLBACK;", file=proc.stdin, flush=True)
            proc.stdin.close()
            check(proc.wait(timeout=8) == 0, "行锁实验未结束")
        order, checkout = future.result()

    run, _ = post("/v2/agent/runs", token, {"order_id": order["id"]})
    path = "/v2/agent/runs/" + str(run["id"])
    for version in range(3):
        run, current = post(path + "/step", token, {"version": version})
        if version == 0:
            first = current
    check(run["phase"] == "review", "必须在人工审批处停下")
    # 仅批准本次脚本刚创建的模拟订单。重复发送同一审批，观察是否再次写库。
    run, approval = post(path + "/approve", token, {"version": 3})
    duplicate, replay = post(path + "/approve", token, {"version": 3})
    check(run["phase"] == "done" and duplicate == run, "重复审批未返回原结果")
    result = {}
    for case, identifier in [("checkout", checkout), ("tool", first),
                             ("approve", approval), ("replay", replay)]:
        spans = read_trace(identifier)
        rows = snapshot(spans)
        names = {s["name"] for s in rows}
        if case == "checkout":
            check(any(s["name"] == "db.select_for_update" and s["slow"]
                      and rows[s["parent"]]["name"] == "checkout.repository" for s in rows),
                  "未找到仓储内的慢锁查询")
        if case == "tool":
            check({"agent.load", "agent.plan", "agent.tool.inspect_order", "agent.commit.step"} <= names,
                  "工具调用缺少阶段")
        if case == "approve":
            check({"agent.commit.approve", "db.update", "db.select_for_update"} <= names,
                  "找不到审批写入")
        if case == "replay":
            check(not {"db.update", "db.insert", "agent.commit.approve"} & names, "重复审批再次写库")
            check(any(f["value"] == "agent.replay" for s in spans for log in s.get("logs", [])
                      for f in log["fields"]), "缺少重放标志")
        result[case] = rows
        print(case, len(rows), "spans", UI + "/trace/" + identifier)
    Path("bin/trace-samples.json").write_text(json.dumps(result, indent=2) + "\n")


if __name__ == "__main__":
    main()
