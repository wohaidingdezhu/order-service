import { test } from "node:test";
import assert from "node:assert/strict";
import sample from "../src/agent-sample.json" with { type: "json" };

test("公开样本仅包含已授权工具、候选和计量，唯一候选没有模型请求", () => {
  const remaining = new Set([
    "inspect_order",
    "count_items",
    "read_cancel_rule",
  ]);
  for (const s of sample) {
    const available = [...remaining].filter(
      (k) => k !== "read_cancel_rule" || !remaining.has("inspect_order"),
    );
    assert.deepEqual([...s.options].sort(), available.sort());
    assert(s.options.includes(s.tool));
    assert(remaining.delete(s.tool));
    if (available.length === 1) {
      assert.deepEqual(Object.keys(s).sort(), ["options", "tool"]);
      continue;
    }
    assert.deepEqual(Object.keys(s).sort(), ["inference", "options", "tool"]);
    assert.deepEqual(Object.keys(s.inference).sort(), ["duration_ms", "usage"]);
    assert.deepEqual(Object.keys(s.inference.usage).sort(), [
      "input",
      "output",
    ]);
    for (const n of [
      s.inference.duration_ms,
      ...Object.values(s.inference.usage),
    ])
      assert(Number.isSafeInteger(n) && n > 0);
  }
  assert.equal(remaining.size, 0);
});
