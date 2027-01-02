// 对已经启动的 make shop 做只读检查。故障响应只在独立浏览器中注入，不停止数据库或模型。
import { chromium } from "playwright-core";
import assert from "node:assert/strict";
const base = "http://127.0.0.1:5177";
const browser = await chromium.launch(
  process.env.CHROME_PATH
    ? { executablePath: process.env.CHROME_PATH }
    : { channel: "chrome" },
);
try {
  const page = await browser.newPage();
  page.setDefaultTimeout(8000);
  const writes = [];
  page.on("request", (r) => {
    if (r.method() !== "GET") writes.push(r.method());
  });
  await page.goto(base + "/#agent");
  const status = page.locator(".agent-health");
  const wait = (message) =>
    status.getByText(message, { exact: true }).waitFor();
  await wait("已检测到 Qwen");
  const steps = await page.locator(".run-panel").innerText();
  const check = status.getByRole("button", { name: "重新检查" });
  const path = "**/v2/agent/status";
  for (const [response, message] of [
    [{ database: true, model: "unavailable" }, "Qwen 暂不可用"],
    [{ database: true, model: "disabled" }, "规则模式"],
    [{ database: false, model: "available" }, "数据库未就绪"],
    [null, "无法确认服务状态"],
  ]) {
    await page.route(
      path,
      (r) => (response ? r.fulfill({ json: response }) : r.abort()),
      { times: 1 },
    );
    await check.click();
    await wait(message);
    for (const width of [320, 390, 1280]) {
      await page.setViewportSize({ width, height: 850 });
      assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth),
        width,
      );
    }
  }
  await check.click();
  await wait("已检测到 Qwen");
  await wait("数据库就绪");
  assert.equal(await page.locator(".run-panel").innerText(), steps);
  assert.deepEqual(writes, []);
  // 代理不接受外站来源或非买家，只有状态 GET 在允许列表。
  for (const [method, headers, code] of [
    ["GET", { "X-Shop-User": "alice", Origin: "https://example.test" }, 403],
    ["GET", { "X-Shop-User": "merchant" }, 403],
    ["POST", { "X-Shop-User": "alice" }, 404],
  ]) {
    const res = await page.request.fetch(base + "/v2/agent/status", {
      method,
      headers,
    });
    assert.equal(res.status(), code);
  }
  console.log(
    "本机状态检查通过，覆盖模型故障、规则模式、数据库异常、断网、恢复和访问权限",
  );
} finally {
  await browser.close();
}
