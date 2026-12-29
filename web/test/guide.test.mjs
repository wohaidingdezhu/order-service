import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { guideEvents, interpret, lookup } from "../src/guide.mjs";

const kb = async (file) =>
  JSON.parse(
    await readFile(
      new URL("../../internal/usecase/assistant/" + file, import.meta.url),
      "utf8",
    ),
  );
const topics = await kb("topics.json");

test("浏览器与 Go 共用检索评测集，引用只使用已存在的项目文档", async () => {
  const cases = await kb("eval.json");
  for (const [question, id] of cases) {
    assert.equal(lookup(topics, question)?.id ?? "", id, question);
    const query = interpret(question);
    assert.equal(query.intent, "guide", question);
    assert.equal(guideEvents(topics, query)[1].topic ?? "", id, question);
  }
  assert.equal(new Set(topics.map((t) => t.id)).size, topics.length);
  for (const item of topics) {
    assert.match(item.doc, /^[a-z]+\.md$/);
    const doc = await readFile(
      new URL("../../docs/" + item.doc, import.meta.url),
      "utf8",
    );
    assert.ok(doc.length > 100);
    assert.ok(item.answer && item.example);
  }
});
test("只携带明确的主题和商品上下文，切换后不沿用旧答案", () => {
  const q = interpret("举个例子", { topic: "coupon" });
  assert.deepEqual(q, { intent: "guide", topic: "coupon" });
  assert.match(guideEvents(topics, q)[1].text, /108.80/);
  assert.equal(guideEvents(topics, interpret("举个例子"))[1].source, "未命中");
  assert.deepEqual(interpret("那键盘呢？", { sku: "GO-MUG" }), {
    intent: "stock",
    sku: "KEYS",
  });
  assert.deepEqual(interpret("它还有多少库存？", { sku: "KEYS" }), {
    intent: "stock",
    sku: "KEYS",
  });
  assert.deepEqual(interpret("我还有几笔待付款？"), { intent: "pending" });
  assert.deepEqual(interpret("咖啡杯库存和待付款"), {
    intent: "overview",
    sku: "GO-MUG",
  });
  assert.equal(interpret("帮我付款").intent, "pay");
  assert.equal(interpret("替我退款").intent, "pay");
  assert.equal(interpret("下单为什么要预扣库存？").intent, "guide");
  assert.throws(() => interpret("库存多少？"), /商品/);
  assert.throws(() => interpret("键盘和杯子还有多少库存？"));
  assert.throws(() => interpret("问".repeat(121)));
});

test("文档检索与 Go 离线基线一致，弱匹配不能强行给出引用", async () => {
  for (const [file, minimum] of [
    ["paraphrases.json", 16],
    ["challenge.json", 4],
  ]) {
    const cases = await kb(file);
    let correct = 0;
    for (const [question, id] of cases) {
      const query = interpret(question);
      assert.equal(query.intent, "guide", question);
      const result = guideEvents(topics, query)[1];
      if (result.topic) assert.equal(result.topic, id, question);
      if ((result.topic ?? "") === id) correct++;
    }
    assert.ok(correct >= minimum);
  }
  const example = guideEvents(
    topics,
    interpret("商品列表为什么显示旧数量？"),
  )[1];
  assert.equal(example.topic, "cache");
  assert.match(example.trace, /BM25/);
});
