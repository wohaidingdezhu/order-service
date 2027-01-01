import longRun from "./paired.json";
import { AdmissionLab, CheckoutTiming } from "./CheckoutTiming";
import { useReducer, useState } from "react";
import data from "./soak.json";
import { medianOf, initialBreaker, transition } from "./diagnostics.mjs";

const stages = [
  [
    "normal",
    "正常下单",
    "12 个执行者循环买杯子，每次建单后立即取消。先看没有额外干扰时的基线。",
  ],
  [
    "locked",
    "行锁干扰",
    "另一个事务反复锁住同一只杯子的库存行，持有约 65 毫秒，再间隔 95 毫秒。观察等待怎样影响最慢的一批请求。",
  ],
  [
    "recovery",
    "解除干扰",
    "停止额外加锁，仍用相同的 12 个执行者下单。对比基线，看短时间内是否恢复。",
  ],
];
const metrics = [
  ["p95", "建单 P95", "ms"],
  ["p99", "建单 P99", "ms"],
  ["rps", "请求吞吐", "次/秒"],
];
export function Diagnostics() {
  const [stage, pick] = useState(1);
  const [metric, choose] = useState(0);
  const [breaker, send] = useReducer(transition, initialBreaker);
  const [field, label, unit] = metrics[metric];
  const [phase, title, note] = stages[stage];
  const sample = longRun.find((r) => r.phase === phase)!;
  const fields = [
    ["建单 P95", sample.p95.toFixed(2) + " ms"],
    ["平均借出连接", sample.connections.toFixed(2) + " / 12"],
    ["空池累计等待", sample.poolWaitMS.toFixed(2) + " ms"],
    ["下单后已取消", sample.orders + " 笔"],
    ["阶段末堆内存", sample.heapMiB + " MiB"],
    ["阶段内 GC", sample.gc + " 次"],
  ];
  const read = (variant: string, key: string) =>
    medianOf(data, variant, phase, key);
  const values = [read("before", field), read("after", field)];
  return (
    <section className="learn waves diagnostics">
      <div className="row">
        <a href="#concurrency">← 高并发实验室</a>
        <a href="#traces">请求追踪实验室</a>
        <a href="#go-core">Go 核心实训</a>
        <a href="#flash">咖啡杯秒杀 →</a>
      </div>
      <h1>订单性能诊断</h1>
      <p>
        先看真实压测数据，再动手模拟 Redis
        故障。这里展示本机实验记录，页面不向服务发起压测。
      </p>
      <div className="wave-tabs">
        {stages.map(([id, name], i) => (
          <button key={id} aria-pressed={i === stage} onClick={() => pick(i)}>
            {name}
          </button>
        ))}
      </div>
      <article className="wave-board" aria-live="polite">
        <div className="row">
          <h2>持续压测 · {title}</h2>
          <small>12 并发 · 每阶段 60 秒 · 单轮实测</small>
        </div>
        <p>{note}</p>
        <CheckoutTiming pairs={sample.breakdown} />
        <div className="soak-facts">
          {fields.map(([k, v]) => (
            <div key={k}>
              <small>{k}</small>
              <b>{v}</b>
            </div>
          ))}
        </div>
        <p>
          额外持锁 {sample.locks} 次，{sample.emptyAcquires}{" "}
          次借连接时遇到空池。累计等待是所有成功借出连接的等待时间之和。建单 P95
          表示约 95% 的建单在该时间内完成。
        </p>
        <details>
          <summary>怎样判断慢在哪里？</summary>
          <p>
            基线 P95 为 {longRun[0].p95} ms，增加行锁后为 {longRun[1].p95}{" "}
            ms，撤掉干扰后为 {longRun[2].p95}{" "}
            ms。先对比行锁与等连接，再看运行时指标。堆和 GC
            包含同进程中的压测客户端，单次快照无法判断内存泄漏。
          </p>
          <p>
            本机复测用 <code>make soak SOAK_SECONDS=60</code>。另用{" "}
            <code>make observe</code>{" "}
            启动临时监控服务，查看连接获取、SQL、调度和异步结算。两套实验独立运行。
          </p>
          <a href="#go-core?topic=scheduler">读懂 GMP 调度 →</a>
        </details>
      </article>
      <AdmissionLab />
      <article className="wave-bench">
        <div className="row">
          <h2>发送方式对照 · {title}</h2>
          <small>12 并发 · 每阶段 5 秒 · 3 轮中位数</small>
        </div>

        <div className="wave-switch">
          {metrics.map(([id, name], i) => (
            <button
              key={id}
              aria-pressed={metric === i}
              onClick={() => choose(i)}
            >
              {name}
            </button>
          ))}
        </div>
        <div aria-live="polite">
          {values.map((v, i) => (
            <div className="wave-bar" key={i}>
              <span>{i ? "批量发送" : "逐条发送"}</span>
              <div>
                <i style={{ width: (100 * v) / Math.max(...values) + "%" }} />
              </div>
              <b>
                {v.toFixed(2)} {unit}
              </b>
            </div>
          ))}
          <p>
            {label}按
            {field === "rps"
              ? "建单和取消的 HTTP 响应总数计算，越高越好。"
              : "单次建单响应时间计算，越低越好。"}
            批量发送让库存、流水、订单事件一起发往
            PostgreSQL，仍由同一事务提交。本次测试中，批量方案在行锁干扰下的 P95
            更高，实际服务保留逐条发送。
          </p>
        </div>
        <div className="wave-figure">
          <b>批量发送时的采样</b>
          <div className="wave-counters">
            <div>
              <small>平均排队</small>
              <b>{read("after", "waiting").toFixed(2)}</b>
            </div>
            <div>
              <small>平均借出连接</small>
              <b>{read("after", "connections").toFixed(2)}</b>
            </div>
            <div>
              <small>额外加锁次数</small>
              <b>{read("after", "locks")}</b>
            </div>
          </div>
        </div>
        <details>
          <summary>查看 3 轮明细</summary>
          <table className="pool-samples">
            <thead>
              <tr>
                <th>轮次</th>
                <th>逐条 · {unit}</th>
                <th>批量 · {unit}</th>
              </tr>
            </thead>
            <tbody>
              {[1, 2, 3].map((i) => (
                <tr key={i}>
                  <td>{i}</td>
                  {["before", "after"].map((k) => (
                    <td key={k}>
                      {medianOf(
                        data.filter((r) => r.trial === i),
                        k,
                        phase,
                        field,
                      ).toFixed(2)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </details>
        <p className="wave-note">
          排队数是等建单名额的请求数。连接数是已借出的数据库连接数，上限为
          12。即使连接还有空位，争抢同一行也会让下单变慢。
        </p>
      </article>
      <article className="wave-bench">
        <h2>Redis 断开时，谁去试探恢复？</h2>
        <p>
          点击 3 次「模拟故障」，再多点一次，看看实际调用数是否增长。跳过 3
          秒冷却，再试一次正常申请。
        </p>
        <div className="wave-figure" aria-live="polite">
          <div className="row">
            <b>
              {breaker.remaining
                ? "已熔断"
                : breaker.open
                  ? "等待探测"
                  : "正常放行"}
            </b>
            <small>交互模拟</small>
          </div>
          <div className="wave-counters">
            <div>
              <small>连续失败</small>
              <b>{breaker.failures}</b>
            </div>
            <div>
              <small>访问 Redis</small>
              <b>{breaker.calls}</b>
            </div>
            <div>
              <small>快速拒绝</small>
              <b>{breaker.blocked}</b>
            </div>
          </div>
          <div>{breaker.last}</div>
        </div>
        <div className="row drill-actions">
          <button className="primary" onClick={() => send("fault")}>
            模拟故障
          </button>
          <button
            className="secondary"
            disabled={!breaker.remaining}
            onClick={() => send("wait")}
          >
            跳过 3 秒
          </button>
          <button className="secondary" onClick={() => send("ok")}>
            正常申请
          </button>
          <button onClick={() => send("rate")}>模拟限频</button>
          <button onClick={() => send("reset")}>重置</button>
        </div>
        <p>
          冷却后只有一个请求能探测。429
          表示服务已响应，故障计数会清零。查询申请与补偿继续走独立路径。
        </p>
        <pre>
          <code>{`// 查看过去一分钟建单耗时的 P95
histogram_quantile(0.95,
  sum by (le) (rate(
    shiwu_http_duration_seconds_bucket{
      route="/v2/orders",method="POST"
    }[1m]
  ))
)`}</code>
        </pre>
        <p>
          本机执行 <code>make observe</code> 启动 Grafana，执行{" "}
          <code>make soak</code> 在隔离测试库复测。两套环境的数据彼此独立。
        </p>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/monitoring.md">
          查看监控面板、压测方法与排障练习 ↗
        </a>
      </article>
    </section>
  );
}
