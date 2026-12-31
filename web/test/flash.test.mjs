import assert from "node:assert/strict";
import test from "node:test";
import { flashRound, flashDemo } from "../src/flash.mjs";
import { initial, transact, api } from "../src/store.mjs";

test("申请、刷新、重复消费、取消共用同一订单，其他账号不能读取", () => {
  const db = initial();
  const invoke = (user, body) => transact(db, user, "/flash", body, "");
  const { round } = invoke("alice");
  assert.equal(invoke("alice", { round }).phase, "queued");
  assert.equal(invoke("alice", { round }).phase, "queued");
  assert.equal(db.orders.length, 0);
  assert.equal(invoke("bob").phase, "ready");
  assert.throws(() => invoke("merchant", { round }), /买家/);
  const order = invoke("alice", { round, action: "consume" });
  assert.equal(order.order_id, 1);
  assert.equal(invoke("alice", { round, action: "replay" }).order_id, 1);
  assert.equal(db.orders.length, 1);
  const mug = db.products.find((p) => p.sku === "GO-MUG");
  assert.equal(mug.stock, 4);
  transact(db, "alice", "/orders/1/cancel", null, "");
  assert.equal(invoke("alice", { round }).order_id, 1);
  assert.equal(mug.stock, 5);
});
test("跨日请求、排队超时和普通订单抢走库存时不产生额外订单", () => {
  const now = Date.parse("2026-01-01T05:00:00Z");
  const round = flashRound(now);
  assert.equal(flashRound(Date.parse("2026-01-01T16:00:00Z")), "2026-01-02");
  const db = initial();
  const send = (user, input, time = now) =>
    flashDemo(db, user, input, () => assert.fail("不应建单"), time);
  assert.throws(() => send("alice", { round: "2025-01-01" }), /场次/);
  send("alice", { round });
  assert.equal(
    send("alice", { round, action: "consume" }, now + 120001).phase,
    "expired",
  );
  send("bob", { round });
  transact(
    db,
    "alice",
    "/place",
    { items: [{ sku: "GO-MUG", quantity: 5 }], coupon: "" },
    "other",
  );
  assert.equal(send("bob", { round, action: "consume" }).phase, "sold_out");
  assert.equal(db.orders.length, 1);
});
test("本机秒杀通过 GET 查询、POST 提交，客户端只传当前场次", async (t) => {
  const request = t.mock.method(globalThis, "fetch", async () =>
    Response.json({ phase: "ready" }),
  );
  await api("alice", "/flash", null, "");
  await api("alice", "/flash", { round: "2026-01-01" }, "");
  const [read, post] = request.mock.calls.map((c) => c.arguments);
  assert.equal(read[0], "/v2/flash");
  assert.equal(read[1].method, "GET");
  assert.equal(post[1].method, "POST");
  assert.deepEqual(JSON.parse(post[1].body), { round: "2026-01-01" });
});
