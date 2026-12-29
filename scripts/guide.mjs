// 只读取明确列出的公开文档，截取指定二级标题后的第一段。构建时检查原文是否变更。
import { readFile, writeFile } from "node:fs/promises";
const dir = new URL("../internal/usecase/assistant/", import.meta.url);
const topics = JSON.parse(await readFile(new URL("topics.json", dir), "utf8"));
const excerpts = {};
for (const { id, title, doc } of topics) {
  if (!["checkout.md", "access.md", "cache.md", "delivery.md"].includes(doc))
    throw Error("未登记文档");
  const content = (
    await readFile(new URL("../../../docs/" + doc, dir), "utf8")
  ).replaceAll("\r\n", "\n");
  const parts = content.split("\n## " + title + "\n\n");
  const excerpt = parts[1]?.split("\n\n")[0].trim();
  if (
    parts.length !== 2 ||
    !excerpt ||
    excerpt.length > 300 ||
    excerpt.includes("\n")
  )
    throw Error("请检查标题和正文 " + title);
  excerpts[id] = excerpt;
}
const dest = new URL("excerpts.json", dir);
const text = JSON.stringify(excerpts, null, 2) + "\n";
if (process.argv.includes("--check")) {
  if ((await readFile(dest, "utf8")).replaceAll("\r\n", "\n") !== text)
    throw Error("文档有更新，请运行 node scripts/guide.mjs");
} else await writeFile(dest, text);
