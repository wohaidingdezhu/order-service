import { readExamples } from "./examples.mjs";
import { build } from "esbuild";
import { mkdir, writeFile, readdir, unlink, rename } from "node:fs/promises";
const shop = process.argv.includes("--shop");
const local = shop || process.argv.includes("--local");
const outdir = shop
  ? "../bin/shop-web/dist-local"
  : local
    ? "dist-local"
    : "dist";
await mkdir(outdir, { recursive: true });
const previous = await readdir(outdir);
const { metafile } = await build({
  entryPoints: ["src/main.tsx"],
  outdir,
  bundle: true,
  metafile: true,
  minify: true,
  entryNames: "[name]-[hash]",
  jsx: "automatic",
  target: "es2022",
  define: {
    __GO_EXAMPLES__: JSON.stringify(await readExamples()),
    __LOCAL__: JSON.stringify(local),
  },
});
const asset = (ext) =>
  "./" +
  Object.keys(metafile.outputs)
    .find((path) => path.endsWith(ext))
    .split("/")
    .pop();
await writeFile(
  outdir + "/index.html.tmp",
  `<!doctype html>
<html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="theme-color" content="#154e41"><title>拾物商店 · 桌面好物</title>
<link rel="icon" href="data:,"><link rel="stylesheet" href="${asset(".css")}">
</head><body><div id="root"></div><script type="module" src="${asset(".js")}"></script></body></html>`,
);

// 后台商店会在构建期间继续接收请求。先写完带内容哈希的资源，再原子切换入口，失败时保留旧版。
await rename(outdir + "/index.html.tmp", outdir + "/index.html");
for (const name of previous)
  if (
    /^main-[A-Z0-9]+\.(css|js)$/.test(name) &&
    ![asset(".css"), asset(".js")].includes("./" + name)
  )
    await unlink(outdir + "/" + name);
