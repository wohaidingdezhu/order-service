import { readExamples } from "./examples.mjs";
import { build } from "esbuild";
import { mkdir, writeFile, readdir, unlink } from "node:fs/promises";
const local = process.argv.includes("--local");
const outdir = local ? "dist-local" : "dist";
await mkdir(outdir, { recursive: true });
for (const name of await readdir(outdir))
  if (/^main-[A-Z0-9]+\.(css|js)$/.test(name))
    await unlink(outdir + "/" + name);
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
  outdir + "/index.html",
  `<!doctype html>
<html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="theme-color" content="#154e41"><title>拾物商店 · 桌面好物</title>
<link rel="icon" href="data:,"><link rel="stylesheet" href="${asset(".css")}">
</head><body><div id="root"></div><script type="module" src="${asset(".js")}"></script></body></html>`,
);
