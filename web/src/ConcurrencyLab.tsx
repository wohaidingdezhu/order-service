import { useState } from "react";
import { PoolLab } from "./PoolLab";
import readings from "./waves.json";

const lessons = [
  {
    name: "最后一件",
    title: "只剩 1 只咖啡杯，谁能买到？",
    hint: "每个人都买一件，使用不同请求编号。猜猜数据库会分配几个订单号。",
    unit: "分配订单号",
    first: "成交",
    other: "库存不足",
    reply: "201 / 409",
    old: "先插入订单，再扣库存。库存不足会回滚，但已经分配的订单号不会退回。",
    now: "锁定商品后立即检查库存，售罄请求提前退出。最后一次扣减仍会校验余量。",
    issue: "先查库存再无条件写入会超卖。旧版已有事务保护，这次减少了失败写入。",
    file: "repo/persistent/checkout/checkout.go",
    code: '-- 按固定顺序获取商品锁，检查余量后再建单\nSELECT sku, price_cents, stock FROM products\nWHERE sku = ANY($1) ORDER BY sku COLLATE "C" FOR UPDATE',
  },
  {
    name: "重复下单",
    title: "同一购物车重发，怎样只创建一单？",
    hint: "同一买家、同一幂等键、同一购物车。假定所有重试都在第一笔请求结束前到达。",
    unit: "进入建单事务",
    first: "新建",
    other: "复用订单",
    reply: "201 / 200",
    old: "所有请求都进入数据库，依次等候同一把锁，再读取已创建的订单。",
    now: "同一进程内只让一个请求建单，其余请求等待同一个结果。跨进程继续依靠数据库校验。",
    issue: "只按幂等键合并会混淆买家，或吞掉同一键下的购物车冲突。",
    file: "usecase/checkout/checkout.go",
    code: "// 先排序商品，再把买家、键、券和明细放进合并键\nid := placement{owner: actor.ID, key: key, coupon: b.Coupon}\ncopy(id.items[:], b.Items)",
  },
  {
    name: "Agent 推进",
    title: "同一步骤点了很多次，模型要算几次？",
    hint: "同一买家对同一任务、同一版本同时提交下一步。模型决策耗时固定为 100 毫秒。",
    unit: "调用规划器",
    first: "保存步骤",
    other: "版本冲突",
    reply: "200 / 409",
    old: "所有请求先做规划，写入检查点时才发现版本已变化。",
    now: "同一检查点只放行一个请求，重复请求立即返回冲突。其他任务遇到模型忙时按规则选工具。",
    issue:
      "大多数请求很快被拒绝，P95 可能远低于实际规划耗时。要同时看整批耗时。",
    file: "usecase/agent/service.go",
    code: "// 同一版本只允许一个规划者，退出时释放占位\nif _, busy := s.steps.LoadOrStore(key, struct{}{}); busy {\n    return entity.Run{}, entity.ErrCheckpoint\n}\ndefer s.steps.Delete(key)",
  },
  {
    name: "并发审批",
    title: "重复批准同一方案，会回补几次库存？",
    hint: "假设这些批准请求完全重叠。订单还在支付期限内，且没有其他操作。",
    unit: "提交审批事务",
    first: "执行取消",
    other: "返回相同结果",
    reply: "200 / 200",
    old: "每次批准都要锁定任务行，读到终态后再返回已保存的结果。",
    now: "相同决定共享一次事务，终态重放只读。批准和拒绝分别进入数据库，由行锁裁决。",
    issue: "HTTP 成功次数不能代表库存回补次数，还要核对库存流水与订单事件。",
    file: "repo/persistent/checkout/agent.go",
    code: "// 锁住任务后，再校验版本和决定\nif err = r.ValidateCommand(cmd, version); err != nil {\n    return err\n}",
  },
];

export function ConcurrencyLab({ pool }: { pool: boolean }) {
  const [topic, pick] = useState(0);
  const [n, size] = useState(32);
  const [metric, selectMetric] = useState<"p50" | "p95" | "p99">("p95");
  const [stage, setStage] = useState(0);
  const [optimized, toggle] = useState(true);
  const lesson = lessons[topic];
  const sample = readings[topic];
  const finished = stage === 2;
  const cost = optimized ? 1 : n;
  return (
    <section className="learn waves">
      <div className="row">
        <a href="#learn">← 学习地图</a>
        <a href="#flash">咖啡杯秒杀</a>
        <a href="#agent">Agent 任务 →</a>
      </div>
      <h1>高并发实验室</h1>
      <p>
        先推演一批同时到达的请求，再对照本机 Go 和 PostgreSQL
        的实测结果。模拟不会写入订单。
      </p>
      <a className="desk-link" href="#diagnostics">
        订单性能诊断 · 持续压测与熔断 →
      </a>
      <div className="wave-tabs">
        {lessons.map((l, i) => (
          <button
            key={l.name}
            aria-pressed={!pool && topic === i}
            onClick={() => {
              if (pool) location.hash = "concurrency";
              pick(i);
              setStage(0);
            }}
          >
            {l.name}
          </button>
        ))}
        <button
          aria-pressed={pool}
          onClick={() => {
            location.hash = "concurrency?case=pool";
          }}
        >
          热点隔离
        </button>
      </div>
      {pool ? (
        <PoolLab />
      ) : (
        <>
          <article className="wave-board">
            <h2>{lesson.title}</h2>
            <p>{lesson.hint}</p>
            <div className="row">
              <label>
                并发数{" "}
                <select
                  aria-label="并发数"
                  value={n}
                  onChange={(e) => {
                    size(Number(e.target.value));
                    setStage(0);
                  }}
                >
                  {[2, 8, 32, 128, 512].map((v) => (
                    <option key={v}>{v}</option>
                  ))}
                </select>
              </label>
              <div className="wave-switch">
                {["优化前", "优化后"].map((label, i) => (
                  <button
                    key={i}
                    aria-pressed={optimized === !!i}
                    onClick={() => toggle(!!i)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
            <div className="wave-figure" aria-live="polite">
              <div className="row">
                <b>{["等待开始", "请求已到达", "执行完毕"][stage]}</b>
                <small>
                  {stage === 0
                    ? "每一格代表一个请求"
                    : finished
                      ? "金色 · " + lesson.first + "　浅绿 · " + lesson.other
                      : "金色 · " + lesson.unit}
                </small>
              </div>
              <div
                aria-hidden="true"
                className={n === 512 ? "wave-dots large" : "wave-dots"}
                style={{
                  gridTemplateColumns:
                    "repeat(" + Math.min(n, n === 512 ? 32 : 16) + ",1fr)",
                }}
              >
                {Array.from({ length: n }, (_, i) => (
                  <i
                    key={i}
                    className={
                      !stage
                        ? ""
                        : finished
                          ? i
                            ? "other"
                            : "winner"
                          : i < cost
                            ? "active"
                            : "other"
                    }
                  />
                ))}
              </div>
              <div className="wave-counters">
                <div>
                  <small>{lesson.unit}</small>
                  <b>{stage ? cost : "—"}</b>
                </div>
                <div>
                  <small>{lesson.first}</small>
                  <b>{finished ? 1 : "—"}</b>
                </div>
                <div>
                  <small>{lesson.other}</small>
                  <b>{finished ? n - 1 : "—"}</b>
                </div>
              </div>
            </div>
            <div className="row">
              <button
                className="primary"
                onClick={() => setStage((stage + 1) % 3)}
              >
                {["同时发起请求", "查看执行结果", "重新推演"][stage]}
              </button>
              <span>
                {finished
                  ? "响应码 · " + lesson.reply
                  : stage
                    ? "切换优化前后，观察工作量"
                    : "交互模拟"}
              </span>
            </div>
            {stage > 0 && (
              <p className="wave-note">{optimized ? lesson.now : lesson.old}</p>
            )}
          </article>
          <article className="wave-bench">
            <div className="row">
              <h2>实测对照</h2>
              <div className="wave-switch">
                {(["p50", "p95", "p99"] as const).map((m) => (
                  <button
                    key={m}
                    aria-pressed={metric === m}
                    onClick={() => selectMetric(m)}
                  >
                    {m.toUpperCase()}
                  </button>
                ))}
              </div>
              <small>固定 128 并发 · 5 轮中位数</small>
            </div>
            {[sample.before, sample.after].map((v, i) => (
              <div className="wave-bar" key={i}>
                <span>{i ? "优化后" : "优化前"}</span>
                <div>
                  <i
                    style={{
                      width:
                        (100 * v[metric]) /
                          Math.max(
                            sample.before[metric],
                            sample.after[metric],
                          ) +
                        "%",
                    }}
                  />
                </div>
                <b>{v[metric].toFixed(2)} ms</b>
              </div>
            ))}
            <p>
              整批完成耗时 {sample.before.elapsed.toFixed(2)} →{" "}
              {sample.after.elapsed.toFixed(2)} ms。{metric.toUpperCase()}{" "}
              按每轮耗时从小到大排列，取第{" "}
              {Math.ceil((128 * Number(metric.slice(1))) / 100)}{" "}
              个响应，包含快速失败。
            </p>
            <p>
              提高到 512 并发后，优化版的 {metric.toUpperCase()} 为{" "}
              {sample.large[metric].toFixed(2)} ms，整批耗时{" "}
              {sample.large.elapsed.toFixed(2)} ms。
            </p>
            <b>容易踩的坑</b>
            <p>{lesson.issue}</p>
            <pre>
              <code>{lesson.code}</code>
            </pre>
            <p>
              在项目根目录执行 <code>make load-test</code> 复现。使用独立测试
              schema，规划器延时由测试模拟。
            </p>
            <div className="row">
              <a
                href={
                  "https://github.com/wohaidingdezhu/order-service/blob/main/internal/" +
                  lesson.file
                }
              >
                阅读实现 ↗
              </a>
              <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/concurrency.md">
                评测方法与练习 ↗
              </a>
            </div>
          </article>
        </>
      )}
    </section>
  );
}
