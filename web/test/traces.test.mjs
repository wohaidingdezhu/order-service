import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
const traces = JSON.parse(
  readFileSync(new URL("../src/traces.json", import.meta.url)),
);

test("演示追踪只含相对时间和固定操作，子阶段在父阶段内", () => {
  for (const spans of Object.values(traces)) {
    assert.equal(spans[0].start, 0);
    assert.equal(spans[0].parent, null);
    for (const [i, row] of spans.entries()) {
      assert.deepEqual(Object.keys(row).sort(), [
        "duration",
        "name",
        "parent",
        "slow",
        "start",
      ]);
      assert.match(
        row.name,
        /^(?:POST \/v2\/(orders|agent\/runs\/:id\/:command)|checkout\.(admission|repository)|agent\.(load|plan|tool\.inspect_order|commit\.(step|approve))|db\.(batch|select_for_update|select|acquire|insert|update|other))$/,
      );
      assert.ok(row.duration >= 0 && row.start >= 0);
      if (i === 0) continue;
      assert.ok(Number.isInteger(row.parent) && row.parent < i);
      const parent = spans[row.parent];
      assert.ok(
        row.start >= parent.start &&
          row.start + row.duration <= parent.start + parent.duration + 1,
      );
    }
  }
});
test("行锁触发慢操作，首次批准写入，重复批准只读", () => {
  assert.ok(
    traces.checkout.some(
      (r) => r.name === "db.select_for_update" && r.slow && r.duration >= 50000,
    ),
  );
  assert.ok(traces.tool.some((r) => r.name === "agent.tool.inspect_order"));
  assert.ok(traces.approve.some((r) => r.name === "db.update"));
  assert.ok(
    !traces.replay.some(
      (r) =>
        r.name.startsWith("agent.commit") ||
        ["db.insert", "db.update"].includes(r.name),
    ),
  );
});
