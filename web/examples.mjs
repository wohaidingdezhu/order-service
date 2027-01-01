import { readFile } from "node:fs/promises";

// 构建时只提取教学用的 Example 函数体。预期结果与 go test 共用 // Output 行。
export async function readExamples() {
  const source = await readFile(
    new URL("../internal/golab/core_test.go", import.meta.url),
    "utf8",
  );
  const examples = {};
  for (const [, id, code, answer] of source
    .replaceAll("\r\n", "\n")
    .matchAll(
      /^func Example_(\w+)\(\) \{\n((?:\t[^\n]*\n|\n)+?)\t\/\/ Output: (.+)\n\}/gm,
    )) {
    if (Object.hasOwn(examples, id)) throw new Error("重复示例 " + id);
    examples[id] = { code: code.trimEnd().replace(/^\t/gm, ""), answer };
  }
  return examples;
}
