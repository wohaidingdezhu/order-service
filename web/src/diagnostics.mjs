// 每次点击代表一个独立的抢购申请。逻辑时间由按钮推进，方便观察半开探测。
export const initialBreaker = {
  failures: 0,
  remaining: 0,
  open: false,
  calls: 0,
  blocked: 0,
  last: "尚未提交",
};
export function transition(state, event) {
  if (event === "reset") return initialBreaker;
  if (event === "wait")
    return { ...state, remaining: 0, last: "冷却结束，下一次请求会探测 Redis" };
  if (state.remaining > 0)
    return {
      ...state,
      blocked: state.blocked + 1,
      last: "503 · 快速拒绝，未访问 Redis",
    };
  const failed = event === "fault";
  const failures = failed ? state.failures + 1 : 0;
  const open = failures >= 3;
  return {
    failures,
    remaining: open ? 3 : 0,
    open,
    calls: state.calls + 1,
    blocked: state.blocked,
    last: failed
      ? "503 · Redis 访问失败"
      : event === "rate"
        ? "429 · Redis 已响应，买家请求过频"
        : "202 · 申请进入队列",
  };
}

export function medianOf(rows, variant, phase, metric) {
  const values = rows
    .filter((r) => r.variant === variant)
    .map((r) => r.stages.find((s) => s.phase === phase)[metric])
    .sort((a, b) => a - b);
  return values[Math.floor(values.length / 2)];
}

// 复制后排序，切换实验时保留每轮原始测量顺序。
export function median(values) {
  const sorted = [...values].sort((a, b) => a - b);
  const middle = Math.floor(sorted.length / 2);
  return sorted.length % 2
    ? sorted[middle]
    : (sorted[middle - 1] + sorted[middle]) / 2;
}
