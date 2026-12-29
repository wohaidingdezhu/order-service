import { test } from "node:test";
import assert from "node:assert/strict";
import { ReadableStream } from "node:stream/web";
import { demoEvents, readEvents } from "../src/assistant.mjs";
import { initial, transact } from "../src/store.mjs";

function feed(text, size = 1) {
  const bytes = new TextEncoder().encode(text);
  return new ReadableStream({
    start(c) {
      for (let i = 0; i < bytes.length; i += size)
        c.enqueue(bytes.slice(i, i + size));
      c.close();
    },
  });
}
const result = 'data: {"kind":"result","text":"库存 3 件"}\r\n\r\n';
test("SSE 可以逐字节读取中文，也能在一个网络分块处理多帧", async () => {
  for (const size of [1, 1024]) {
    const seen = [];
    await readEvents(
      feed(result + 'data: {"kind":"done","text":"查询完成"}\n\n', size),
      (e) => seen.push(e.text),
      new AbortController().signal,
    );
    assert.deepEqual(seen, ["库存 3 件", "查询完成"]);
  }
});
test("断流和后端失败不能被当成完整结果，取消后不再渲染", async () => {
  const c = new AbortController();
  await assert.rejects(
    readEvents(feed(result), () => {}, c.signal),
    /提前结束/,
  );
  await assert.rejects(
    readEvents(
      feed('data: {"kind":"error","text":"查询中断"}\n\n'),
      () => {},
      c.signal,
    ),
    /查询中断/,
  );
  const events = [];
  await assert.rejects(
    readEvents(
      feed(result + result, 1024),
      (e) => {
        events.push(e);
        c.abort();
      },
      c.signal,
    ),
    { name: "AbortError" },
  );
  assert.equal(events.length, 1);
});
test("助手按账号汇总，跳过超时订单，拒绝付款，不改动库存和订单", () => {
  const db = initial();
  const basket = { items: [{ sku: "GO-MUG", quantity: 1 }], coupon: "" };
  const a = transact(db, "alice", "/place", basket, "1");
  transact(db, "bob", "/place", basket, "2");
  const q = { intent: "overview", sku: "GO-MUG" };
  assert.match(demoEvents(db, "alice", q)[3].text, /1 笔，合计 ¥29.90/);
  a.expires_at = new Date(0).toISOString();
  const before = structuredClone(db);
  const events = demoEvents(db, "alice", q);
  assert.match(events[1].text, /库存 4 件/);
  assert.match(events[3].text, /0 笔/);
  assert.equal(demoEvents(db, "alice", { intent: "pay" })[0].kind, "denied");
  assert.throws(() => demoEvents(db, "support", q));
  assert.deepEqual(db, before);
});
