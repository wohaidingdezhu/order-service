// 这项实验会创建并取消一笔模拟订单。只连接 make observe 的临时商店，避免误用开发库。
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { readFile } from "node:fs/promises";
import { once } from "node:events";
import { chromium } from "playwright-core";

// --model 用于 make observe-ai。只比较当前测试前后的计数增量，请在无其他任务的实验环境运行。
const model = process.argv.includes("--model");
async function counters(request) {
  const expr =
    'shiwu_agent_plans_total{result="ok"} or shiwu_agent_tokens_total or shiwu_agent_model_seconds_count';
  const res = await request.get("http://127.0.0.1:19090/api/v1/query", {
    params: { query: expr },
  });
  const values = (await res.json()).data.result;
  return Object.fromEntries(
    values.map(({ metric, value }) => [
      metric.direction || metric.result || "calls",
      Number(value[1]),
    ]),
  );
}

const port = execFileSync(
  "docker",
  ["port", "shiwu-monitor-api-1", "18080/tcp"],
  { encoding: "utf8" },
).trim();
assert.equal(port, "127.0.0.1:18080", "请先运行 make observe");
assert.match(
  await readFile("../.env", "utf8"),
  /^HTTP_ADDR=127\.0\.0\.1:18080$/m,
);

// 使用后台商店时必须确认 5177 确实属于隔离栈，避免对其他代理下单。
const shop = process.argv.includes("--shop");
if (shop)
  assert.equal(
    execFileSync("docker", ["port", "shiwu-monitor-shopweb-1", "5177/tcp"], {
      encoding: "utf8",
    }).trim(),
    "127.0.0.1:5177",
  );
const server = shop
  ? null
  : spawn(process.execPath, ["serve.mjs"], {
      stdio: ["ignore", "pipe", "inherit"],
    });
let browser;
try {
  if (server)
    await Promise.race([
      once(server.stdout, "data"),
      once(server, "exit").then(() => {
        throw Error("本机代理启动失败，请检查 5177 端口");
      }),
    ]);
  browser = await chromium.launch(
    process.env.CHROME_PATH
      ? { executablePath: process.env.CHROME_PATH }
      : { channel: "chrome" },
  );
  const page = await browser.newPage({ viewport: { width: 390, height: 860 } });
  page.setDefaultTimeout(model ? 18000 : 10000);
  const click = (name) =>
    page.getByRole("button", { name, exact: true }).click();
  await page.goto("http://127.0.0.1:5177/");
  await click("加入购物车 咖啡杯");
  await click("购物车 1 件");
  const placed = page.waitForResponse(
    (r) => r.url().endsWith("/v2/orders") && r.status() === 201,
  );
  await click("提交订单");
  const order = await (await placed).json();
  assert(Number.isSafeInteger(order.id) && order.id > 0);
  await page.locator(`a[href="#agent?order=${order.id}"]`).click();
  await page.getByText("数据库就绪", { exact: true }).waitFor();
  if (model) await page.getByText("已检测到 Qwen", { exact: true }).waitFor();
  await click("重新检查");
  await page.locator(".agent-health button:enabled").waitFor();
  const created = page.waitForResponse(
    (r) =>
      r.url().endsWith("/v2/agent/runs") && r.request().method() === "POST",
  );
  await page
    .locator(".run-grid aside .focus-order")
    .filter({ hasText: "创建任务" })
    .click();
  const task = await (await created).json();
  assert.equal(task.order.id, order.id);
  const baseline = model ? await counters(page.request) : null;
  const path = "/v2/agent/runs/" + task.id;
  const stats = { steps: 0, approvals: 0, details: 0 };
  let failDetail = false;
  await page.route("**/v2/agent/runs/*", async (route) => {
    assert.equal(new URL(route.request().url()).pathname, path);
    stats.details++;
    // 首次核对审批时也断网，必须保留手动核对入口。
    if (failDetail) {
      failDetail = false;
      return route.abort();
    }
    return route.continue();
  });
  await page.route("**/v2/agent/runs/*/*", async (route) => {
    const url = new URL(route.request().url()).pathname;
    if (url === path + "/step") {
      stats.steps++;
      if (stats.steps === 1) return route.abort(); // 第一次没送达，数据库仍是版本 0。
      if (stats.steps > 2) return route.continue();
    } else {
      assert.equal(url, path + "/approve");
      stats.approvals++;
      failDetail = true;
    }
    // 等待真实 Go 服务提交，再切断回程。浏览器只知道请求失败。
    const response = await route.fetch({ maxRetries: 0 });
    assert.equal(response.status(), 200);
    await route.abort();
  });
  await click("单步执行");
  await page.getByText(/暂未看到新检查点/).waitFor();
  assert.equal(await page.getByRole("button", { name: "单步执行" }).count(), 0);
  await click("重新核对结果");
  await click("运行到审批");
  await page.getByText(/已回读检查点 1 · 可继续/).waitFor();
  if (model) await page.locator(".run-panel .model-usage").first().waitFor();
  await page.waitForTimeout(900);
  assert.equal(stats.steps, 2);
  await click("继续运行");
  await click("核对并批准");
  await click("批准并取消订单");
  await page.getByText(/暂时无法核对提交结果/).waitFor();
  assert.equal(
    await page.getByRole("button", { name: "核对并批准" }).count(),
    0,
  );
  const detail = page.waitForResponse((r) => r.url().endsWith(path));
  await click("重新核对结果");
  await page.getByText(/已重新核对检查点 4/).waitFor();
  const done = page.locator(".run-panel .agent-mode").getByText("已执行");
  await done.waitFor();
  const snapshot = await (await detail).json();
  await page.reload();
  await done.waitFor();
  assert.deepEqual(stats, { steps: 4, approvals: 1, details: 5 });

  if (model) {
    const { steps } = snapshot;
    const calls = steps.filter((s) => s.inference);
    assert(calls.length >= 1 && calls.every((s) => s.source === "本机 Qwen"));
    let ms = 0,
      input = 0,
      output = 0;
    for (const { inference: m } of calls) {
      ms += m.duration_ms;
      input += m.usage.input;
      output += m.usage.output;
    }
    // 刷新后仍应展示同一份计量。规则和买家审批都不能增加模型请求数。
    assert.deepEqual(
      await page.locator(".run-panel .usage-summary b").allTextContents(),
      [calls.length + " 次", ms + " ms", input + output + " Token"],
    );
    const expected = {
      calls: baseline.calls + calls.length,
      ok: baseline.ok + calls.length,
      input: baseline.input + input,
      output: baseline.output + output,
    };
    let actual;
    for (let i = 0; i < 20; i++) {
      actual = await counters(page.request);
      if (actual.calls >= expected.calls) break;
      await page.waitForTimeout(400);
    }
    assert.deepEqual(actual, expected);
    console.log("页面、持久化检查点与 Prometheus 增量一致", {
      calls: calls.length,
      ms,
      input,
      output,
    });
  }
  // 只检查固定的跨度名。批量导出有延迟，轮询时不再调用订单服务。
  const trace = (await detail).headers()["x-trace-id"];
  assert.match(trace, /^[a-f0-9]{32}$/);
  let names = [];
  for (let i = 0; i < 40; i++) {
    const res = await page.request.get(
      "http://127.0.0.1:16686/api/traces/" + trace,
    );
    if (res.ok()) {
      names = (await res.json()).data[0].spans
        .map((s) => s.operationName)
        .sort();
      if (
        names.includes("db.select") &&
        names.includes("GET /v2/agent/runs/:id")
      )
        break;
    }
    await page.waitForTimeout(250);
  }
  assert.deepEqual(names, [
    "GET /v2/agent/runs/:id",
    "db.acquire",
    "db.select",
  ]);
  console.log("丢包恢复通过，批准一次，最终核对只读数据库", stats);
} finally {
  await browser?.close();
  server?.kill();
}
