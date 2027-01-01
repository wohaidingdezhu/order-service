import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  initialBreaker,
  transition,
  median,
  medianOf,
} from "../src/diagnostics.mjs";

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

test("按同一笔建单的两段合计选出分位点，数据与三个阶段互相对应", () => {
  const rows = JSON.parse(
    readFileSync(new URL("../src/paired.json", import.meta.url)),
  );
  assert.deepEqual(
    rows.map((r) => r.phase),
    ["normal", "locked", "recovery"],
  );
  for (const r of rows) {
    assert.ok(r.orders > 0 && r.seconds >= 60);
    assert.equal(r.locks > 0, r.phase === "locked");
    assert.deepEqual(
      r.breakdown.map((s) => s.percentile),
      [50, 95, 99],
    );
    let last = 0;
    for (const { admissionMS: a, repositoryMS: b } of r.breakdown) {
      assert.ok(a >= 0 && b >= 0 && a + b > 0 && a + b + 0.02 >= last);
      last = a + b;
    }
  }
});
test("队列基准保留五次原始值，读取中位数不改动次序", () => {
  const rows = JSON.parse(
    readFileSync(new URL("../src/admission.json", import.meta.url)),
  );
  assert.deepEqual(
    rows.map((r) => r.waiting),
    [1, 64, 512],
  );
  const before = structuredClone(rows);
  assert.deepEqual(
    rows.map((r) => [median(r.before), median(r.after)]),
    [
      [91.3, 90.31],
      [596.4, 92.05],
      [4119, 93.2],
    ],
  );
  for (const row of rows)
    assert.ok(row.before.length === 5 && row.after.length === 5);
  assert.deepEqual(rows, before);
});
