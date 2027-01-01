import topics from "../../internal/usecase/assistant/topics.json" with { type: "json" };

// 由 store 的同一个浏览器锁包住任务和订单写入。Pages 仅模拟检查点，没有模型或服务端权限。
export function workflow(db, user, path, body, change) {
  if (!["alice", "bob"].includes(user)) throw Error("仅买家可以使用");
  const runs = db.runs ?? [];
  const mine = runs.filter((r) => r.owner === user);
  const active = (r) => ["running", "review"].includes(r.phase);
  const now = () => new Date().toISOString();
  const getOrder = (id) =>
    db.orders.find((o) => o.id === id && o.owner === user);
  const conflict = () => {
    throw Error("任务已变化，请刷新任务后再操作");
  };
  if (path === "/agent/runs") {
    if (body == null) {
      const sorted = mine.sort(
        (a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id,
      );
      return [
        ...sorted.filter(active),
        ...sorted.filter((r) => !active(r)).slice(0, 10),
      ];
    }
    const order = getOrder(body.order_id);
    if (!order) throw Error("订单不存在");
    if (!["pending", "completed"].includes(order.status))
      throw Error("仅待支付和已完成订单可创建任务");
    const old = mine.find((r) => active(r) && r.order.id === order.id);
    if (old) return old;
    const { id, items, total_cents, status, expires_at, coupon } = order;
    db.nextRun ??= 1;
    const run = {
      id: db.nextRun++,
      owner: user,
      order: {
        id,
        items: structuredClone(items),
        total_cents,
        status,
        expires_at,
        coupon,
      },
      phase: "running",
      steps: [],
      updated_at: now(),
    };
    db.runs = [run, ...runs];
    return run;
  }
  const detail = /^\/agent\/runs\/([1-9]\d*)$/.exec(path);
  if (detail && body == null) {
    const saved = mine.find((r) => r.id === Number(detail[1]));
    if (!saved) throw Error("任务不存在");
    return saved;
  }
  const parts = /^\/agent\/runs\/(\d+)\/(step|stop|approve|reject)$/.exec(path);
  const run = parts && mine.find((r) => r.id === Number(parts[1]));
  if (!run) throw Error("任务不存在");
  const cmd = parts[2],
    version = body?.version;
  const terminal = { approve: "done", reject: "rejected", stop: "stopped" }[
    cmd
  ];
  if (terminal && terminal === run.phase && version === run.steps.length - 1)
    return run;
  if (
    version !== run.steps.length ||
    run.phase !== (["step", "stop"].includes(cmd) ? "running" : "review")
  )
    conflict();
  const cancel = run.order.status === "pending",
    action = cancel ? "cancel" : "return";
  const tools = ["inspect_order", "read_" + action + "_rule", "count_items"];
  const add = (tool, result, phase, source = "浏览器规则") => {
    const options =
      cmd === "step" && phase !== "stale"
        ? [[tools[0], tools[2]], [tools[1], tools[2]], [tools[2]]][version]
        : undefined;
    run.steps.push({ tool, result, source, options });
    run.phase = phase;
    run.updated_at = now();
    return run;
  };
  if (cmd === "stop" || cmd === "reject")
    return add(cmd, "任务已结束，未修改订单。", terminal, "买家");
  const o = getOrder(run.order.id);
  if (
    !o ||
    !["pending", "completed"].includes(o.status) ||
    o.status !== run.order.status ||
    o.total_cents !== run.order.total_cents ||
    o.expires_at !== run.order.expires_at ||
    o.coupon !== run.order.coupon ||
    JSON.stringify(o.items) !== JSON.stringify(run.order.items)
  )
    return add(
      "recheck",
      "订单已变化或超过支付期限，原方案失效。",
      "stale",
      "系统",
    );
  if (cmd === "step") {
    if (version === 0)
      return add(
        tools[0],
        "订单 #" +
          o.id +
          " · " +
          (cancel ? "待支付" : "已完成") +
          " · ¥" +
          (o.total_cents / 100).toFixed(2),
        "running",
      );
    if (version === 1)
      return add(
        tools[1],
        topics.find((t) => t.id === (cancel ? "cancel" : "refund")).answer,
        "running",
      );
    if (version === 2)
      return add(
        tools[2],
        "整单共 " +
          o.items.length +
          " 种商品，合计 " +
          o.items.reduce((n, x) => n + x.quantity, 0) +
          " 件。",
        "review",
      );
    conflict();
  }
  if (
    cmd !== "approve" ||
    version !== 3 ||
    !tools.every((tool) => run.steps.some((s) => s.tool === tool))
  )
    conflict();
  const changed = change("/orders/" + o.id + "/" + action);
  if (changed.status !== (cancel ? "cancelled" : "returning"))
    return add("recheck", "原方案失效。", "stale", "系统");
  return add(
    action,
    cancel ? "订单已取消，库存已回补。" : "已提交整单退货申请，等待客服处理。",
    "done",
    "买家批准",
  );
}
