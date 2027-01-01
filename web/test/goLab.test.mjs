import test from "node:test";
import assert from "node:assert/strict";
import { access } from "node:fs/promises";
import { readExamples } from "../examples.mjs";
import { lessons } from "../src/goLessons.mjs";

test("Go 实训与真实 Go Example 一一对应，业务源码可定位", async () => {
  const examples = await readExamples();
  assert.deepEqual(
    Object.keys(examples),
    lessons.map((l) => l.id),
  );
  assert.equal(lessons.length, 12);
  for (const l of lessons) {
    const { code, answer } = examples[l.id];
    assert.match(code, /\/\//);
    assert.ok(answer.trim() && answer !== l.wrong);
    assert.equal(l.steps.length, 3);
    await access("../" + l.path);
  }
});
