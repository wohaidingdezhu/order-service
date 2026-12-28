import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { initial, transact } from "../src/store.mjs";

const order = {
  items: [
    { sku: "GO-MUG", quantity: 2 },
    { sku: "GO-BOOK", quantity: 1 },
  ],
  coupon: "SAVE10",
};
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
    transact(db, "alice", "/orders/1/" + action);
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
