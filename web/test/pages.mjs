// 用全新浏览器上下文读取本次构建，模拟 GitHub Pages 子路径。任何未打包的请求都算失败。
import { chromium } from "playwright-core";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

const base = "https://shop.example.test/order-service/";
const browser = await chromium.launch(
  process.env.CHROME_PATH
    ? { executablePath: process.env.CHROME_PATH }
    : { channel: "chrome" },
);
try {
  for (const width of [375, 1280]) {
    const page = await browser.newPage({ viewport: { width, height: 850 } });
    page.setDefaultTimeout(6500);
    const issues = [];
    page.on("pageerror", (e) => issues.push(e.message));
    await page.route("**/*", async (route) => {
      const url = route.request().url();
      const file = url.slice(base.length).split("#")[0] || "index.html";
      if (
        !url.startsWith(base) ||
        !/^(index\.html|main-[A-Z0-9]+\.(js|css))$/.test(file)
      ) {
        issues.push("静态站出现非预期请求");
        return route.abort();
      }
      await route.fulfill({
        body: await readFile("dist/" + file),
        contentType: file.endsWith("js")
          ? "application/javascript"
          : file.endsWith("css")
            ? "text/css"
            : "text/html; charset=utf-8",
      });
    });
    await page.goto(base);
    const click = (name) =>
      page.getByRole("button", { name, exact: true }).click();
    const fits = async () =>
      assert.equal(
        await page.evaluate(() => document.documentElement.scrollWidth),
        width,
      );
    const order = page.locator("article.order").first();
    await click("加入购物车 咖啡杯");
    await click("加入购物车 Go 实战手册");
    await click("购物车 2 件");
    await click("增加 咖啡杯");
    await page.getByRole("checkbox").check();
    await click("提交订单");
    await order.getByText("合计 ¥108.80").waitFor();
    await page.getByText("订单助手", { exact: true }).click();
    await click("查库存和待付款");
    await click("停止查询");
    await page.getByText(/已停止/).waitFor();
    await click("重新查询 · 咖啡杯");
    await page.getByText("查询完成", { exact: true }).waitFor();
    await page.getByText("待支付 1 笔，合计 ¥108.80。").waitFor();
    await fits();
    const log = page.locator(".agent-log");
    const ask = async (text) => {
      await page.getByLabel("输入问题").fill(text);
      await click("发送");
      await log.locator(".agent-question").filter({ hasText: text }).waitFor();
      await log.getByText("查询完成", { exact: true }).waitFor();
    };
    await ask("退款后积分怎么算？");
    assert.ok(
      (await log.locator(".guide-link").getAttribute("href")).endsWith(
        "/docs/delivery.md#" + encodeURIComponent("收货积分与退款扣回"),
      ),
    );
    await click("追问 · 举个例子 →");
    await log.getByText(/净积分为 0/).waitFor();
    await log.getByText("查询完成", { exact: true }).waitFor();
    await ask("那键盘呢？");
    await ask("它还有多少库存？");
    await log.getByText(/机械键盘当前库存/).waitFor();
    await ask("商品列表为什么显示旧数量？");
    await log.getByText("核对原文与检索分数").click();
    await log
      .locator("blockquote")
      .getByText(/Redis 暂时不可用/)
      .waitFor();
    await log.locator("meter").first().waitFor();
    await fits();
    await ask("明天会下雨吗");
    assert.equal(await log.locator(".guide-link").count(), 0);
    await page.getByText(/前面的对话/).click();
    await fits();
    await click("清空对话");
    assert.equal(await page.locator(".agent-log,.agent-history").count(), 0);
    await click("替我付款");
    await page.getByText(/助手没有支付权限/).waitFor();
    await page.getByText("← 我的订单").click();
    for (const action of [
      "模拟支付",
      "模拟发货",
      "确认收货",
      "申请退货",
      "模拟退款",
    ]) {
      const staff = action === "模拟发货" || action === "模拟退款";
      if (staff) {
        assert.equal(
          await page.getByRole("button", { name: action, exact: true }).count(),
          0,
        );
        await order
          .getByText(action === "模拟发货" ? "去商户发货 →" : "去客服退款 →")
          .click();
        await page.locator(".workbench .order").waitFor();
        assert.equal(
          new URL(page.url()).hash,
          (action === "模拟发货" ? "#merchant" : "#support") + "?id=1",
        );
      }
      await fits();
      await click(action);
      await click("确定" + action);
      if (staff) await page.getByText("返回我的订单 →").click();
      if (action === "确认收货")
        await order.getByText(/演示积分 \+108/).waitFor();
    }
    await order.getByText(/演示积分 0/).waitFor();
    await page.reload();
    await order.locator("summary").click();
    assert.equal(await order.locator(".events li").count(), 6);
    for (const who of ["商户", "客服"])
      assert.equal(
        await order.locator(".events li").filter({ hasText: who }).count(),
        1,
      );
    await click("切换账号");
    await click("Bob");
    await page.locator(".empty").waitFor();
    await page.getByText("学习地图", { exact: true }).click();
    await page.getByText("Go 核心实训", { exact: true }).click();
    await page.locator('a[href="#go-core?topic=slice"]').first().click();
    await click("2 · 复制元素");
    await page.getByText(/Clone 分配独立的数组/).waitFor();
    await click("BOOK BOOK");
    await page.getByText(/再试一次。/).waitFor();
    await click("MUG BOOK");
    await page.getByText(/答对了。/).waitFor();
    await page.reload();
    await page.getByText("已答对 1 / 12").waitFor();
    await fits();
    await page.getByText("← 学习地图").click();
    await page.getByText("高并发实验室 →").click();
    await page.getByText(/订单性能诊断 ·/).click();
    await page.getByText("请求追踪实验室", { exact: true }).click();
    await page.getByText("一笔慢订单卡在哪里？").waitFor();
    await page
      .locator(".trace-note code")
      .getByText("db.select_for_update")
      .waitFor();
    await click("工具选择");
    await page.locator(".trace-line").filter({ hasText: "核对订单" }).click();
    await page.getByText("agent.tool.inspect_order", { exact: true }).waitFor();
    await click("首次批准");
    await fits();
    await click("重复批准");
    assert.equal(
      await page.locator(".trace-stats b").last().textContent(),
      "0 次",
    );
    await page.getByText("← 订单性能诊断").click();
    await page.getByText("持续压测 · 行锁干扰").waitFor();
    await click("P99");
    await page.getByText(/取排在第 99%/).waitFor();
    await page.getByText("为什么不能把两个 P95 相加？").click();
    await click("归还一个名额");
    await page.getByText("还在等 511 人").waitFor();
    await click("64 人");
    await page.getByText("还在等 64 人").waitFor();
    await click("归还一个名额");
    await page.getByText(/完整扫描检查 64 张票/).waitFor();
    await click("重置队列");
    await click("P50");
    await page.getByText("怎样判断慢在哪里？").click();
    await fits();
    await click("建单 P99");
    await click("正常下单");
    await click("请求吞吐");
    await page.getByText("查看 3 轮明细").click();
    assert.equal(await page.locator(".pool-samples tbody tr").count(), 3);
    for (let i = 0; i < 4; i++) await click("模拟故障");
    assert.deepEqual(
      await page
        .locator(".wave-counters")
        .last()
        .locator("b")
        .allTextContents(),
      ["3", "3", "1"],
    );
    await click("跳过 3 秒");
    await click("正常申请");
    await page.getByText("正常放行", { exact: true }).waitFor();
    await fits();
    await page.getByText("← 高并发实验室").click();
    await page.getByLabel("并发数").selectOption("128");
    for (const scene of ["最后一件", "重复下单", "Agent 推进", "并发审批"]) {
      await click(scene);
      await click("同时发起请求");
      const values = page.locator(".wave-counters b");
      assert.equal(await values.first().textContent(), "1");
      await click("优化前");
      assert.equal(await values.first().textContent(), "128");
      await click("优化后");
      await click("查看执行结果");
      assert.deepEqual(await values.allTextContents(), ["1", "1", "127"]);
      await fits();
    }
    await page.getByLabel("并发数").selectOption("512");
    await click("P99");
    await page.getByText(/优化版的 P99/).waitFor();
    await click("同时发起请求");
    await fits();
    await click("热点隔离");
    await click("试买一本书");
    await page.getByText("买书也在等连接").waitFor();
    await click("隔离后");
    await page.getByText("买书能立即借到连接").waitFor();
    await page.getByLabel("抢购人数").selectOption("600");
    await page.getByText(/收到 503/).waitFor();
    assert.deepEqual(await page.locator(".wave-counters b").allTextContents(), [
      "3",
      "512",
      "85",
    ]);
    await page.getByText("查看每轮记录").click();
    assert.equal(await page.locator(".pool-samples tbody tr").count(), 5);
    await fits();
    await click("最后一件");
    await page.getByLabel("并发数").waitFor();
    await page.getByText("← 学习地图").click();
    await page.getByText("403 · 权限不足").waitFor();
    await click("商户");
    await page.getByText("200 · 允许处理").waitFor();
    await click("模拟令牌过期");
    await page.getByText("401 · 先刷新令牌").waitFor();
    await click("刷新令牌");
    await page.getByText("200 · 允许处理").waitFor();
    await fits();
    // 演示账号 Bob 没有历史订单，直接从新任务验证两次刷新、拒绝越权与审批。
    await page.goto(base + "#agent");
    await page.getByText("创建咖啡杯演示订单", { exact: true }).click();
    // 回放必须独立于浏览器订单。切换三个样本不能推进刚创建的任务。
    assert.equal(await page.locator(".agent-health").count(), 0);
    const startHelp = page.getByText("如何在本机启动真实 Agent", {
      exact: true,
    });
    await startHelp.click();
    await page.getByText("make shop", { exact: true }).waitFor();
    await fits();
    await startHelp.click();
    const persistence = page.getByText("重启后怎样找回任务？", { exact: true });
    await persistence.click();
    await page.getByText("make shop-verify", { exact: true }).waitFor();
    await page.getByText("make shop-vault-backup", { exact: true }).waitFor();
    await fits();
    await persistence.click();
    const replay = page.getByText("查看 Qwen 实测回放", { exact: true });
    await replay.click();
    const samples = JSON.parse(await readFile("src/agent-sample.json", "utf8"));
    const shots = page.locator(".replay-track button");
    assert.equal(await shots.count(), 3);
    for (const [i, s] of samples.entries()) {
      await shots.nth(i).click();
      assert.equal(
        await page.locator(".replay-detail code").textContent(),
        s.tool,
      );
      assert.equal(await page.locator(".replay-options .chosen").count(), 1);
      if (s.inference) {
        const { usage, duration_ms } = s.inference;
        await page
          .getByText(
            `请求 ${duration_ms} ms · 输入 ${usage.input} / 输出 ${usage.output} Token`,
            { exact: true },
          )
          .waitFor();
      } else await page.getByText(/只剩一个可用工具/).waitFor();
      await fits();
    }
    await replay.click();
    assert.equal(
      await page.locator(".run-panel li, .run-panel .usage-summary").count(),
      0,
    );
    const drop = page.getByLabel("模拟下次响应丢失", { exact: true });
    await drop.check();
    await click("运行到审批");
    await page.getByText(/已回读检查点 1 · 可继续/).waitFor();
    assert.equal(await drop.isChecked(), false);
    await page.waitForTimeout(950);
    await fits();
    await page.getByText(/已保存 1 .*3 步/).waitFor();
    await page.reload();
    await page.getByText("查看工具选择与检查点").click();
    await page.getByText(/检查点 1 · 继续时/).waitFor();
    await click("继续运行");
    await page.getByText("请审批 · 取消订单").waitFor();
    await page.reload();
    await page.getByText("请审批 · 取消订单").waitFor();
    assert.equal(await page.locator(".run-panel li").count(), 3);
    await click("核对并批准");
    await fits();
    await click("返回核对");
    await drop.check();
    await click("核对并批准");
    await click("批准并取消订单");
    await page.getByText(/已回读检查点 4 · 已执行/).waitFor();
    assert.equal(await page.locator(".run-panel li").count(), 4);
    await fits();
    await page.getByText("订单已取消，库存已回补。").waitFor();
    await page.getByText("创建咖啡杯演示订单", { exact: true }).click();
    await click("运行到审批");
    await page.getByText(/已保存 1 .*3 步/).waitFor();
    await click("终止任务");
    await page.locator(".run-panel .agent-mode").getByText("已终止").waitFor();
    await page.waitForTimeout(900);
    await page.reload();
    await page.locator(".run-panel .agent-mode").getByText("已终止").waitFor();
    assert.equal(await page.locator(".run-panel li").count(), 2);
    await fits();
    await page.goto(base + "#flash");
    await click("申请抢购");
    await page.getByText("名额已预占，等待建单").waitFor();
    await page.reload();
    await click("消费消息并建单");
    await page.getByText(/已生成订单 #/).waitFor();
    await click("模拟重复投递");
    await page.getByText(/已复用原订单/).waitFor();
    await page.getByText("查看 128 位买家的并发测试").click();
    await fits();
    await page.reload();
    await page.getByText(/已生成订单 #/).waitFor();
    // 当前浏览器上下文只属于本次测试，用 25 笔合成待办覆盖首屏之外的单号。
    await page.evaluate(() => {
      const key = "shiwu-store-v1";
      const db = JSON.parse(localStorage.getItem(key));
      db.orders = Array.from({ length: 25 }, (_, i) => ({
        ...db.orders[0],
        id: 25 - i,
        status: "paid",
      }));
      localStorage.setItem(key, JSON.stringify(db));
    });
    await page.getByText("工作台", { exact: true }).click();
    await page.getByText("订单 #1", { exact: true }).waitFor();
    await click("下一页");
    await page.getByText("订单 #11", { exact: true }).waitFor();
    await page.getByRole("searchbox").fill("#25");
    await click("查找");
    await page.getByText("订单 #25", { exact: true }).waitFor();
    await page.reload();
    await page.getByText("订单 #25", { exact: true }).waitFor();
    assert.equal(await page.locator(".workbench .order").count(), 1);
    await fits();
    await page.getByRole("searchbox").fill("0");
    await click("查找");
    await page.getByRole("alert").waitFor();
    assert.deepEqual(issues, []);
    await page.close();
    console.log(width + "px 订单、角色、积分、账号隔离和学习实验通过");
  }
} finally {
  await browser.close();
}
