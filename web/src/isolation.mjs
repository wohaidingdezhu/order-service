// 只推演杯子还被锁住时的瞬间。先拿走一条实验连接，再给抢购者分配余下的名额。
export function poolSnapshot(requests, isolated) {
  const hot = Math.min(requests, isolated ? 3 : 11);
  const waiting = Math.min(requests - hot, isolated ? 512 : Infinity);
  return {
    hot,
    free: 12 - 1 - hot,
    waiting,
    rejected: requests - hot - waiting,
  };
}

// 每轮只有一笔买书请求，五轮耗时取中位数。
export function medianBookMs(rows) {
  const ms = rows.map((r) => r.bookMs).sort((a, b) => a - b);
  return ms[Math.floor(ms.length / 2)];
}
