import { guideEvents } from "./guide.mjs";
import { initial, storageKey } from "./store.mjs";

// 网络分块可能切在中文字符中间，一个分块也可能包含多条消息。先增量解码，再按空行拆帧。
export async function readEvents(stream, receive, signal) {
  const reader = stream.getReader();
  const decode = new TextDecoder("utf-8", { fatal: true });
  let buffer = "";
  try {
    while (true) {
      const { value, done } = await reader.read();
      signal.throwIfAborted();
      if (done) throw Error("连接提前结束，请重新查询。");
      buffer += decode.decode(value, { stream: true });
      const frames = buffer.split(/\r?\n\r?\n/);
      buffer = frames.pop();
      for (const frame of frames) {
        signal.throwIfAborted();
        const data = frame
          .split(/\r?\n/)
          .filter((line) => line.startsWith("data:"))
          .map((line) => line.slice(5))
          .join("\n");
        if (!data) continue;
        const event = JSON.parse(data);
        if (event.kind === "error") throw Error(event.text);
        if (
          !["result", "tool", "done", "denied"].includes(event.kind) ||
          typeof event.text !== "string"
        )
          throw Error("无法识别助手响应");
        receive(event);
        if (event.kind === "done" || event.kind === "denied") return;
      }
    }
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

export async function queryAPI(user, body, receive, signal) {
  const response = await fetch("/v2/assistant/stream", {
    method: "POST",
    headers: { "X-Shop-User": user, "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal,
  });
  if (!response.ok)
    throw Error((await response.json()).message || "助手暂不可用");
  if (
    !response.body ||
    !response.headers.get("Content-Type")?.startsWith("text/event-stream")
  )
    throw Error("未收到事件流");
  await readEvents(response.body, receive, signal);
}

// Pages 用只读快照教学。过期订单不计入待付金额，不在助手里写订单或修改库存。
export function demoEvents(db, user, body, now = Date.now()) {
  if (!["alice", "bob"].includes(user)) throw Error("仅买家可以查询");
  const { intent, sku } = body;
  if (intent === "pay")
    return [
      {
        kind: "denied",
        text: "助手没有支付权限，也不能代为下单、取消、发货、收货或退款。请在对应业务页面核对并自行确认。",
      },
    ];
  if (!["overview", "stock", "pending"].includes(intent))
    throw Error("不支持此操作");
  const events = [];
  if (intent !== "pending") {
    events.push({ kind: "tool", text: "getStock(" + sku + ")" });
    const product = db.products.find((p) => p.sku === sku);
    let stock = product?.stock;
    for (const o of db.orders) {
      if (o.status === "pending" && Date.parse(o.expires_at) <= now) {
        stock += o.items.find((line) => line.sku === sku)?.quantity ?? 0;
      }
    }
    events.push({
      kind: "result",
      source: "演示库存",
      text: product
        ? product.name + "当前库存 " + stock + " 件。"
        : "没有找到该商品。",
    });
  }
  if (intent !== "stock") {
    events.push({ kind: "tool", text: "pendingSummary(当前买家)" });
    const orders = db.orders.filter(
      (o) =>
        o.owner === user &&
        o.status === "pending" &&
        Date.parse(o.expires_at) > now,
    );
    const sum = orders.reduce((s, o) => s + o.total_cents, 0);
    events.push({
      kind: "result",
      source: "演示订单",
      text:
        "待支付 " +
        orders.length +
        " 笔，合计 ¥" +
        (sum / 100).toFixed(2) +
        "。",
    });
  }
  events.push({ kind: "done", text: "查询完成" });
  return events;
}

export async function queryDemo(user, body, receive, signal, topics) {
  const steps =
    body.intent === "guide"
      ? guideEvents(topics, body)
      : demoEvents(
          JSON.parse(localStorage.getItem(storageKey)) ?? initial(),
          user,
          body,
        );
  for (const e of steps) {
    signal.throwIfAborted();
    receive(e);
    if (e.kind !== "done" && e.kind !== "denied")
      await new Promise((resolve) => setTimeout(resolve, 280));
  }
}
