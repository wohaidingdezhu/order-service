import { test } from "node:test";
import assert from "node:assert/strict";
import { readCheckpoint, submitOnce } from "../src/recovery.mjs";
const before = { id: 3, order: { id: 7 }, steps: [1, 2, 3], phase: "review" };
const saved = { ...before, steps: [1, 2, 3, 4], phase: "done" };
const valid = () => true;
const offline = async () => {
  throw Error("网络断开");
};

test("正常写入无需回读，模拟丢包与真实异常都只写一次", async () => {
  for (const mode of ["ok", "drop", "error"]) {
    let writes = 0,
      reads = 0;
    const result = await submitOnce(
      before,
      async () => {
        writes++;
        if (mode === "error") throw Error("未收到响应");
        return saved;
      },
      async (id) => {
        reads++;
        assert.equal(id, 3);
        return saved;
      },
      valid,
      mode === "drop",
    );
    assert.equal(result.run, saved);
    assert.equal(result.recovered, mode !== "ok");
    assert.deepEqual([writes, reads], [1, mode === "ok" ? 0 : 1]);
  }
});
test("并发审批以回读阶段为准，旧版本也不能视为已批准", async () => {
  for (const run of [before, { ...saved, phase: "rejected" }]) {
    const result = await submitOnce(before, offline, async () => run, valid);
    assert.equal(result.run.phase, run.phase);
    assert.equal(result.reason, "网络断开");
  }
});
test("回读失败、串单或检查点倒退均不可用", async () => {
  await assert.rejects(submitOnce(before, offline, offline, valid), /网络断开/);
  for (const change of [
    { id: 2 },
    { order: { id: 3 } },
    { steps: [1] },
    { steps: null },
  ]) {
    await assert.rejects(
      readCheckpoint(before, async () => ({ ...saved, ...change })),
      /不匹配/,
    );
  }
});
test("终止任务后丢弃迟到的写响应和正在回读的结果", async () => {
  let alive = true;
  const stop = () => {
    alive = false;
    return saved;
  };
  assert.equal(await submitOnce(before, offline, stop, () => alive), null);
  assert.equal(
    await submitOnce(before, offline, assert.fail, () => alive),
    null,
  );
  alive = true;
  assert.equal(await submitOnce(before, stop, assert.fail, () => alive), null);
});
