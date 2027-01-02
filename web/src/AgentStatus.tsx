import { useState, useEffect } from "react";

const modes = {
  available: "已检测到 Qwen",
  unavailable: "Qwen 暂不可用",
  disabled: "规则模式",
};
type Snapshot = { database: boolean; model: keyof typeof modes };

// 仅本机页面加载检查器。检查失败不改变订单、检查点或审批按钮，避免监控影响实际操作。
export function AgentStatus({ user }: { user: string }) {
  const [snapshot, show] = useState<Snapshot | null>(null);
  const [pending, checking] = useState(true);
  const [revision, recheck] = useState(0);
  useEffect(() => {
    let timer: number | undefined;
    let request: AbortController | undefined;
    function stop() {
      window.clearTimeout(timer);
      request?.abort();
    }
    async function inspect() {
      stop();
      if (document.hidden) return;
      const controller = new AbortController();
      request = controller;
      checking(true);
      const deadline = window.setTimeout(() => controller.abort(), 6500);
      try {
        const response = await fetch("/v2/agent/status", {
          headers: { "X-Shop-User": user },
          signal: controller.signal,
          cache: "no-store",
        });
        if (!response.ok) throw Error();
        const data = await response.json();
        if (
          typeof data?.database !== "boolean" ||
          !Object.hasOwn(modes, data.model)
        )
          throw Error();
        if (request === controller) show(data);
      } catch {
        if (request === controller) show(null);
      } finally {
        window.clearTimeout(deadline);
        if (request === controller) {
          checking(false);
          timer = window.setTimeout(inspect, 30000);
        }
      }
    }
    function visibility() {
      if (document.hidden) {
        stop();
        request = undefined;
      } else void inspect();
    }
    void inspect();
    document.addEventListener("visibilitychange", visibility);
    return () => {
      stop();
      request = undefined;
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [user, revision]);
  return (
    <div className="agent-health">
      <div className="health-line">
        <div role="status">
          {snapshot ? (
            <>
              <span>Go 在线</span>
              <span data-warn={!snapshot.database}>
                {snapshot.database ? "数据库就绪" : "数据库未就绪"}
              </span>
              <span data-warn={snapshot.model === "unavailable"}>
                {modes[snapshot.model]}
              </span>
            </>
          ) : (
            <span data-warn={!pending}>
              {pending ? "正在检查服务…" : "无法确认服务状态"}
            </span>
          )}
        </div>
        <button disabled={pending} onClick={() => recheck((n) => n + 1)}>
          重新检查
        </button>
      </div>
      <p>
        {!snapshot
          ? pending
            ? "正在读取本机状态。"
            : "请检查本机代理和 Go 服务。后台商店可运行 make shop-status。"
          : !snapshot.database
            ? "订单库暂时不可用。请先核对已保存的进度。"
            : snapshot.model === "available"
              ? "检查只读取模型清单。实际调用请看每一步的来源与 Token 用量。"
              : snapshot.model === "disabled"
                ? "当前服务按规则选择工具。运行 make shop 可启用本机模型。"
                : "未检测到目标模型。工具选择失败时 Go 会按规则继续，仍需人工审批。"}
      </p>
    </div>
  );
}
