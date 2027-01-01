// 任务编号和订单编号都要对上。只接受同一版本或更新版本，防止旧响应让界面倒退。
export async function readCheckpoint(before, read) {
  const saved = await read(before.id);
  if (
    saved?.id !== before.id ||
    saved.order?.id !== before.order.id ||
    !Array.isArray(saved.steps) ||
    saved.steps.length < before.steps.length
  )
    throw Error("回读的任务或版本不匹配");
  return saved;
}

// 写请求只发送一次。超时或版本冲突时，另一个标签页也可能已经作出不同的决定。
// 以持久化结果为准，不能根据发出的命令推断执行结果。
export async function submitOnce(before, write, read, valid, drop = false) {
  let reason = "";
  try {
    const run = await write();
    if (!drop) return valid() ? { run, recovered: false, reason } : null;
    // Pages 实验只丢弃返回值。保存仍由原来的事务完成。
  } catch (error) {
    if (error instanceof Error) reason = error.message;
  }
  if (!valid()) return null;
  const run = await readCheckpoint(before, read);
  return valid() ? { run, recovered: true, reason } : null;
}
