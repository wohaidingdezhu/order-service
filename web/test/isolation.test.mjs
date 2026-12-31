import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { poolSnapshot, medianBookMs } from "../src/isolation.mjs";
import { api } from "../src/store.mjs";

test("连接池模拟覆盖刚好满载和超出等待上限两个边界", () => {
  assert.equal(poolSnapshot(10, false).free, 1);
  assert.equal(poolSnapshot(11, false).free, 0);
  assert.equal(poolSnapshot(515, true).rejected, 0);
  assert.equal(poolSnapshot(516, true).rejected, 1);
  assert.deepEqual(poolSnapshot(600, true), {
    hot: 3,
    free: 8,
    waiting: 512,
    rejected: 85,
  });
  for (let n = 1; n <= 600; n++)
    for (const isolated of [true, false]) {
      const s = poolSnapshot(n, isolated);
      assert.equal(s.free + s.hot + 1, 12);
      assert.equal(s.waiting + s.hot + s.rejected, n);
    }
});
test("买书实验逐轮核对占用连接、库存和解锁顺序", () => {
  const samples = JSON.parse(
    readFileSync(new URL("../src/isolation.json", import.meta.url), "utf8"),
  );
  for (const [rows, isolated] of [
    [samples.before, false],
    [samples.after, true],
  ]) {
    assert.equal(rows.length, 5);
    for (const row of rows) {
      assert.equal(row.mugs, 5);
      assert.equal(row.used, poolSnapshot(128, isolated).hot + 1);
      assert.equal(row.beforeUnlock, isolated);
    }
    assert.equal(medianBookMs(rows), isolated ? 19.8 : 413.42);
  }
});
test("服务繁忙时展示等待提示，不自动重发订单", async (t) => {
  const request = t.mock.method(globalThis, "fetch", async () =>
    Response.json(
      { code: "checkout_busy", message: "请至少等 1 秒再用原请求编号重试" },
      { status: 503, headers: { "Retry-After": "1" } },
    ),
  );
  await assert.rejects(
    api("alice", "/place", { items: [] }, "test-key"),
    /原请求编号重试/,
  );
  assert.equal(request.mock.callCount(), 1);
  assert.equal(
    request.mock.calls[0].arguments[1].headers["Idempotency-Key"],
    "test-key",
  );
});
