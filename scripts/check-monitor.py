"""只读检查本机的监控实验服务，验证面板、数据源、告警规则及各面板查询。"""
import json
import time
from urllib.parse import urlencode
from urllib.request import urlopen


def get(port, path):
    with urlopen(f"http://127.0.0.1:{port}{path}", timeout=4) as response:
        return json.load(response)


def query(expr):
    data = get(19090, "/api/v1/query?" + urlencode({"query": expr}))
    if data["status"] != "success":
        raise RuntimeError("PromQL 执行失败")
    return data["data"]["result"]


def verify():
    for expr in ['up{job="shiwu"}', "shiwu_flash_sample_ok"]:
        values = query(expr)
        if len(values) != 1 or values[0]["value"][1] != "1":
            raise RuntimeError(f"{expr} 尚未就绪")
    rules = get(19090, "/api/v1/rules")["data"]["groups"]
    checks = [r for group in rules for r in group["rules"]]
    if len(checks) != 4 or any(r["health"] != "ok" for r in checks):
        raise RuntimeError("请核对告警规则加载和计算状态")
    if get(13000, "/api/datasources/uid/shiwu-prom/health")["status"] != "OK":
        raise RuntimeError("Grafana 无法访问 Prometheus")
    panels = get(13000, "/api/dashboards/uid/shiwu-orders")["dashboard"]["panels"]
    if len(panels) != 10:
        raise RuntimeError("监控面板没有完整加载")
    for panel in panels:
        for target in panel["targets"]:
            query(target["expr"])
    print("采集目标和数据源正常，10 个面板的查询可执行，4 条规则正常计算。")


if __name__ == "__main__":
    # 首次启动时 Grafana 与 Prometheus 还需要时间完成配置与第一轮采样。
    for i in range(12):
        try:
            verify()
            break
        except (RuntimeError, OSError, KeyError):
            if i == 11:
                raise
            time.sleep(2)
