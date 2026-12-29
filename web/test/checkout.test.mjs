import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { initial, transact, paginate } from "../src/store.mjs";

const order = {
  items: [
    { sku: "GO-MUG", quantity: 2 },
    { sku: "GO-BOOK", quantity: 1 },
  ],
  coupon: "SAVE10",
};
const operator = (action) =>
  action === "ship" ? "merchant" : action === "refund" ? "support" : "alice";
const place = (db, body = order) =>
  transact(db, "alice", "/place", body, "test");
test("商品数据与 SQL 种子一致", async () => {
  const sql = await readFile(
    new URL("../../migrations/demo.sql", import.meta.url),
    "utf8",
  );
  for (const p of initial().products)
    assert.ok(
      sql.includes(
        "('" +
          p.sku +
          "', '" +
          p.name +
          "', " +
          p.price_cents +
          ", " +
          p.stock +
          ")",
      ),
    );
});
test("多商品整单回滚、优惠券与幂等", () => {
  const db = initial();
  assert.throws(() =>
    place(db, {
      ...order,
      items: [order.items[0], { sku: "GO-BOOK", quantity: 99 }],
    }),
  );
  assert.deepEqual(db, initial());
  const o = place(db);
  assert.equal(o.total_cents, 10880);
  assert.equal(place(db).id, o.id);
  assert.equal(db.products[0].stock, 3);
  assert.throws(() => place(db, { ...order, coupon: "" }));
  assert.throws(() => transact(db, "bob", "/orders/1/pay"));
  assert.throws(() => transact(db, "alice", "/orders/1/ship"));
  for (const action of [
    "pay",
    "pay",
    "ship",
    "pay",
    "receive",
    "return",
    "refund",
    "refund",
  ])
    transact(db, operator(action), "/orders/1/" + action);
  assert.equal(o.status, "refunded");
  assert.deepEqual(db.products, initial().products);
});
test("超时和取消只释放一次库存", () => {
  for (const action of ["cancel", "expire"]) {
    const db = initial(),
      o = place(db);
    if (action === "expire") o.expires_at = new Date(0).toISOString();
    for (let i = 0; i < 2; i++) transact(db, "alice", "/orders/1/cancel");
    assert.equal(o.status, action === "expire" ? "expired" : "cancelled");
    assert.deepEqual(db.products, initial().products);
  }
});

test("订单记录只跟随状态改变，重试不会多发积分", () => {
  const db = initial(),
    o = place(db);
  for (const action of ["pay", "ship", "receive", "receive", "pay"])
    transact(db, operator(action), "/orders/1/" + action);
  assert.deepEqual(
    o.events.map((e) => e.status),
    ["pending", "paid", "shipped", "completed"],
  );
  assert.equal(o.events.at(-1).points, 108);
  for (const action of ["return", "refund", "refund"])
    transact(db, operator(action), "/orders/1/" + action);
  assert.equal(o.events.length, 6);
  assert.equal(
    o.events.reduce((n, e) => n + e.points, 0),
    0,
  );
});
test("状态计数不受游标影响，整页无多余空页", () => {
  const orders = Array.from({ length: 40 }, (_, i) => ({
    id: 40 - i,
    status: i % 2 ? "paid" : "pending",
  }));
  const first = paginate(orders, { status: "paid" }),
    next = paginate(orders, { status: "paid", before: first.next_before });
  assert.deepEqual(first.counts, { paid: 20, pending: 20 });
  assert.equal(first.items.length, 10);
  assert.equal(next.items.length, 10);
  assert.equal(next.next_before, 0);
  assert.equal(
    new Set([...first.items, ...next.items].map((x) => x.id)).size,
    20,
  );
});

test("旧订单没有发放积分，升级后退款也不扣分", () => {
  const db = initial(),
    o = place(db);
  o.status = "completed";
  delete o.events;
  for (const action of ["return", "refund", "refund"])
    transact(db, operator(action), "/orders/1/" + action);
  assert.deepEqual(
    o.events.map((e) => e.points),
    [0, 0],
  );
  assert.deepEqual(db.products, initial().products);
});

test("买家不能自行发货或退款，工作台只返回职责内的任务", () => {
  const db = initial(),
    o = place(db);
  transact(db, "alice", "/orders/1/pay");
  assert.throws(() => transact(db, "alice", "/orders/1/ship"), /无权/);
  assert.throws(() => transact(db, "support", "/orders/1/ship"), /无权/);
  assert.throws(() => transact(db, "merchant", "/orders"), /无权/);
  assert.throws(() => transact(db, "alice", "/tasks"), /无权/);
  const list = transact(db, "merchant", "/tasks").items;
  assert.equal(list.length, 1);
  assert.equal(list[0].owner, undefined);
  assert.equal(transact(db, "support", "/tasks").items.length, 0);
  for (const a of ["ship", "receive", "return"])
    transact(db, operator(a), "/orders/1/" + a);
  assert.throws(() => transact(db, "alice", "/orders/1/refund"), /无权/);
  assert.equal(transact(db, "support", "/tasks").items.length, 1);
  transact(db, "support", "/orders/1/refund");
  assert.deepEqual(
    o.events.map((e) => e.actor_role),
    ["buyer", "buyer", "merchant", "buyer", "buyer", "support"],
  );
});

test("第 25 笔待办可以直达，前页发生变化不会丢掉下一页首项", () => {
  const db = initial();
  db.orders = Array.from({ length: 25 }, (_, i) => ({
    id: 25 - i,
    status: "paid",
    items: [],
    total_cents: 100,
  }));
  const tasks = (q) => transact(db, "merchant", "/tasks", q);
  assert.equal(tasks().next_after, 20);
  transact(db, "merchant", "/orders/1/ship");
  assert.deepEqual(
    tasks({ after: 20, limit: 5 }).items.map((o) => o.id),
    [21, 22, 23, 24, 25],
  );
  assert.equal(tasks({ after: 20, limit: 5 }).next_after, 0);
  assert.equal(tasks({ id: 25 }).items[0].id, 25);
  assert.equal(transact(db, "support", "/tasks", { id: 25 }).items.length, 0);
  assert.throws(() => tasks({ id: 0 }));
  assert.throws(() => tasks({ id: 25, after: 0 }));
});
