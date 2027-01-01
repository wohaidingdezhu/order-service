import { test } from "node:test";
import assert from "node:assert/strict";
import { initial, transact } from "../src/store.mjs";
const base = "/agent/runs";
const prepare = () => {
  const db = initial();
  transact(
    db,
    "alice",
    "/place",
    { items: [{ sku: "GO-MUG", quantity: 2 }], coupon: "" },
    "test",
  );
  return db;
};
const start = (db) => transact(db, "alice", base, { order_id: 1 });
const act = (db, cmd, version, user = "alice") =>
  transact(db, user, base + "/1/" + cmd, { version });
test("任务按买家隔离，保存后恢复，重复审批只回补一次", () => {
  let db = prepare();
  start(db);
  assert.throws(() => act(db, "approve", 0));
  act(db, "step", 0);
  db = JSON.parse(JSON.stringify(db));
  assert.equal(start(db).steps.length, 1);
  assert.throws(() => act(db, "step", 0));
  assert.deepEqual(transact(db, "bob", base, null), []);
  assert.throws(() => act(db, "step", 1, "support"));
  act(db, "step", 1);
  assert.equal(act(db, "step", 2).phase, "review");
  assert.equal(db.orders[0].status, "pending");
  assert.throws(() => act(db, "approve", 3, "bob"));
  for (let i = 0; i < 2; i++) assert.equal(act(db, "approve", 3).phase, "done");
  assert.throws(() => act(db, "reject", 3));
  assert.equal(db.products.find((p) => p.sku === "GO-MUG").stock, 5);
  assert.equal(db.orders[0].events.length, 2);
});
test("审批前已支付、拒绝方案、终止任务都不能继续取消", () => {
  for (const cmd of ["reject", "stop", "pay"]) {
    const db = prepare();
    start(db);
    if (cmd === "stop") act(db, cmd, 0);
    else {
      for (let i = 0; i < 3; i++) act(db, "step", i);
      if (cmd === "pay") {
        transact(db, "alice", "/orders/1/pay");
        assert.equal(act(db, "approve", 3).phase, "stale");
      } else act(db, "reject", 3);
    }
    assert.throws(() => act(db, "approve", 3));
    assert.equal(db.orders[0].status, cmd === "pay" ? "paid" : "pending");
  }
});
test("已完成订单只申请整单退货，不代替客服退款", () => {
  const db = prepare();
  for (const cmd of ["pay", "ship", "receive"])
    transact(db, cmd === "ship" ? "merchant" : "alice", "/orders/1/" + cmd);
  start(db);
  for (let i = 0; i < 3; i++) act(db, "step", i);
  act(db, "approve", 3);
  assert.equal(db.orders[0].status, "returning");
  assert.equal(db.products.find((p) => p.sku === "GO-MUG").stock, 3);
});
test("回读按任务号和买家过滤，历史列表截断也能找回早期检查点", () => {
  const db = prepare();
  for (let i = 0; i < 11; i++) {
    const { id } = start(db);
    transact(db, "alice", base + "/" + id + "/stop", { version: 0 });
  }
  const before = structuredClone(db);
  assert.equal(
    transact(db, "alice", base, null).some((r) => r.id === 1),
    false,
  );
  assert.equal(transact(db, "alice", base + "/1", null).phase, "stopped");
  assert.throws(() => transact(db, "bob", base + "/1", null), /任务不存在/);
  assert.deepEqual(db, before);
});
