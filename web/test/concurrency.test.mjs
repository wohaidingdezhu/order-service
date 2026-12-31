import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

test("高并发实验室的耗时等于每个场景 5 轮记录的中位数", () => {
  const read = (path) => readFileSync(new URL(path, import.meta.url), "utf8");
  const samples = JSON.parse(read("../src/waves.json"));
  const [header, ...data] = read("../../docs/concurrency-results.csv")
    .trim()
    .split(/\r?\n/);
  const columns = header.split(",");
  const rows = data.map((line) => {
    const fields = line.split(",");
    return Object.fromEntries(columns.map((key, i) => [key, fields[i]]));
  });
  assert.deepEqual(
    samples.map((s) => s.scenario),
    ["last_item", "same_key", "step", "approve"],
  );
  assert.equal(rows.length, 60);
  for (const sample of samples) {
    for (const [group, variant, size] of [
      ["before", "before", 128],
      ["after", "after", 128],
      ["large", "after", 512],
    ]) {
      const waves = rows.filter(
        (row) =>
          row.scenario === sample.scenario &&
          row.variant === variant &&
          Number(row.n) === size,
      );
      assert.deepEqual(
        waves.map((row) => Number(row.round)),
        [1, 2, 3, 4, 5],
      );
      for (const metric of ["elapsed", "p50", "p95", "p99"]) {
        const values = waves
          .map((row) => Number(row[metric + "_ms"]))
          .sort((a, b) => a - b);
        assert.equal(
          sample[group][metric],
          values[2],
          [sample.scenario, group, metric].join(" "),
        );
      }
    }
  }
});
