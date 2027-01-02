// 与浏览器走同一条代理链。检查静态文件和只读接口，不创建订单或运行工具。
const base = "http://127.0.0.1:5177";
async function check(path, headers = {}) {
  const response = await fetch(base + path, {
    headers,
    redirect: "error",
    signal: AbortSignal.timeout(8000),
  });
  if (!response.ok) throw Error();
  return response;
}
let stage = "前端";
try {
  const html = await (await check("/")).text();
  const assets = Array.from(
    html.matchAll(/"\.(\/main-[A-Z0-9]+\.(?:js|css))"/g),
    (match) => match[1],
  );
  if (
    !assets.some((a) => a.endsWith(".js")) ||
    !assets.some((a) => a.endsWith(".css"))
  )
    throw Error();
  for (const file of assets) await (await check(file)).arrayBuffer();
  stage = "Go 接口";
  const { database, model } = await (
    await check("/v2/agent/status", { "X-Shop-User": "alice" })
  ).json();
  console.log(
    "前端正常 · Go 在线 · " +
      (database ? "数据库就绪" : "数据库未就绪") +
      " · " +
      (model === "available"
        ? "已检测到 Qwen"
        : model === "disabled"
          ? "规则模式"
          : "Qwen 暂不可用"),
  );
  console.log(base + "/#agent");
  if (database !== true || model !== "available") process.exitCode = 1;
} catch {
  console.error(
    stage + "检查失败。请确认 Docker 正在运行，在项目根目录执行 make shop。",
  );
  process.exitCode = 1;
}
