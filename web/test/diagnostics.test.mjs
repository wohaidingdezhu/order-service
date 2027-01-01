import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { initialBreaker, transition, medianOf } from "../src/diagnostics.mjs";

test("连续失败、快速拒绝、探测失败、限频与恢复", () => {
  let s = initialBreaker;
  const submit = (event) => {
    s = transition(s, event);
  };
  for (let i = 0; i < 3; i++) submit("fault");
  submit("ok");
  assert.deepEqual([s.calls, s.blocked, s.remaining], [3, 1, 3]);
  submit("wait");
  submit("fault");
  assert.equal(s.remaining, 3);
  submit("wait");
  submit("rate");
  assert.deepEqual([s.calls, s.failures, s.open], [5, 0, false]);
  submit("reset");
  assert.deepEqual(s, initialBreaker);
});

test("交替实测的分位数、请求数、锁干扰与面板中位数一致", () => {
  const data = JSON.parse(
    readFileSync(new URL("../src/soak.json", import.meta.url)),
  );
  assert.equal(data.length, 6);
  for (const variant of ["before", "after"]) {
    const rows = data.filter((r) => r.variant === variant);
    assert.deepEqual(
      rows.map((r) => r.trial),
      [1, 2, 3],
    );
    for (const r of rows) {
      assert.deepEqual(
        r.stages.map((s) => s.phase),
        ["normal", "locked", "recovery"],
      );
      for (const s of r.stages) {
        assert.equal(s.locks > 0, s.phase === "locked");
        assert.ok(s.p50 <= s.p95 && s.p95 <= s.p99);
        assert.ok(
          Math.abs(s.rps * s.seconds - 2 * s.orders) < s.rps * 0.005 + 0.1,
        );
        assert.ok(s.connections <= 12 && s.waiting <= 12);
      }
    }
  }
  assert.equal(medianOf(data, "before", "locked", "p95"), 112.45);
  assert.equal(medianOf(data, "after", "locked", "p95"), 166.22);
});
