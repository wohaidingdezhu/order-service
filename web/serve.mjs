import { sessionFor } from "./session.mjs";
import { pipeline } from "node:stream/promises";
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";

// 仅限本机演示。只代理约定路由，禁止浏览器跨站调用或指定任意上游主机。
// Compose 只注入四个演示身份。固定上游服务名，不允许浏览器指定转发目的地。
const inLab = process.env.SHOP_COMPOSE_WEB === "1";
const config = inLab
  ? process.env
  : Object.fromEntries(
      (
        (await readFile("../.env", "utf8")) +
        "\n" +
        (await readFile("../.env.staff", "utf8"))
      )
        .trim()
        .split(/\r?\n/)
        .map((line) => line.split("=")),
    );
const host = "127.0.0.1:5177";
if (!inLab && !/^127\.0\.0\.1:\d+$/.test(config.HTTP_ADDR))
  throw Error("HTTP_ADDR 需要绑定到 127.0.0.1");
const base = inLab ? "http://api:18080" : "http://" + config.HTTP_ADDR;
const sessions = new Map(
  ["alice", "bob", "merchant", "support"].map((user) => [
    user,
    sessionFor(base, config[user.toUpperCase() + "_TOKEN"]),
  ]),
);
createServer(async (req, res) => {
  const send = (status, content, type = "application/json") => {
    res.writeHead(status, {
      "Content-Type": type,
      "Cache-Control": "no-store",
      "X-Frame-Options": "DENY",
    });
    res.end(content);
  };
  try {
    const origin = "http://" + host;
    if (
      req.headers.host !== host ||
      (req.headers.origin && req.headers.origin !== origin)
    )
      return send(403, "{}");
    const { pathname, search } = new URL(req.url, origin);
    if (
      req.method === "GET" &&
      (pathname === "/" || /^\/main-[A-Z0-9]+\.(css|js)$/.test(pathname))
    ) {
      const file = pathname === "/" ? "/index.html" : pathname;
      return send(
        200,
        await readFile("dist-local" + file),
        file.endsWith("js")
          ? "text/javascript"
          : file.endsWith("css")
            ? "text/css"
            : "text/html",
      );
    }
    const user = req.headers["x-shop-user"];
    const access = sessions.get(user);
    const stream = pathname === "/v2/assistant/stream" && req.method === "POST";
    const agent =
      (req.method === "GET" && pathname === "/v2/agent/status") ||
      (req.method === "GET" &&
        /^\/v2\/agent\/runs\/[1-9]\d*$/.test(pathname)) ||
      pathname === "/v2/agent/runs" ||
      (req.method === "POST" &&
        /^\/v2\/agent\/runs\/\d+\/(step|approve|reject|stop)$/.test(pathname));
    const flash = pathname === "/v2/flash";
    const allowed =
      req.method === "GET"
        ? /^\/(v1\/products|v2\/orders|v2\/tasks)$/
        : /^\/v2\/orders(\/\d+\/(cancel|pay|ship|receive|return|refund))?$/;
    if (
      !access ||
      !["GET", "POST"].includes(req.method) ||
      (!agent && !flash && !stream && !allowed.test(pathname))
    )
      return send(404, "{}");
    let body = "";
    for await (const chunk of req) {
      body += chunk;
      if (body.length > 4096) return send(413, "{}");
    }
    const legacy = pathname === "/v1/products";
    if (legacy && !["alice", "bob"].includes(user)) return send(403, "{}");
    const token = legacy
      ? config[user.toUpperCase() + "_TOKEN"]
      : await access();
    const headers = { "Content-Type": "application/json" };
    if (req.headers["idempotency-key"])
      headers["Idempotency-Key"] = req.headers["idempotency-key"];
    // 代理转发 SSE 时保留流式边界，浏览器中断后也停止后端查询。
    const controller = new AbortController();
    res.once("close", () => controller.abort());
    const timer = setTimeout(
      () => controller.abort(),
      stream || agent ? 18000 : 8000,
    );
    timer.unref();
    res.once("close", () => clearTimeout(timer));
    const forward = (value) =>
      fetch(base + pathname + search, {
        method: req.method,
        headers: { ...headers, Authorization: "Bearer " + value },
        body: body || undefined,
        redirect: "error",
        signal: controller.signal,
      });
    let result = await forward(token);
    // 仅在认证层拒绝请求时重建会话。业务冲突、403 和网络超时不自动重发。
    if (!legacy && result.status === 401) {
      await result.body?.cancel();
      result = await forward(await access(token));
    }
    if (stream && result.ok && result.body) {
      res.writeHead(200, {
        "Content-Type": "text/event-stream; charset=utf-8",
        "Cache-Control": "no-store",
        "X-Frame-Options": "DENY",
      });
      await pipeline(result.body, res);
      return;
    }
    const retry = result.headers.get("Retry-After");
    if (retry && (result.status === 503 || result.status === 429))
      res.setHeader("Retry-After", retry);
    // 仅转发由 Go 生成的固定长度追踪编号。浏览器不接触导出器或采集凭证。
    const trace = result.headers.get("X-Trace-ID");
    if (trace && /^[a-f0-9]{32}$/.test(trace))
      res.setHeader("X-Trace-ID", trace);
    const source = result.headers.get("X-Catalog-Source");
    if (source) res.setHeader("X-Catalog-Source", source);
    send(result.status, await result.text());
  } catch {
    if (res.destroyed || res.headersSent) {
      res.destroy();
      return;
    }
    send(
      502,
      JSON.stringify({
        message: inLab
          ? "未连上 Go 服务，请用 make shop-status 检查"
          : "无法访问本地服务，请检查 make dev 是否正在运行",
      }),
    );
  }
}).listen(5177, inLab ? "0.0.0.0" : "127.0.0.1", () =>
  console.log("本地商店 http://" + host),
);
