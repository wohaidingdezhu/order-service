import { useState } from "react";
import traces from "./traces.json";

const scenarios = [
  [
    "checkout",
    "行锁下单",
    "一笔慢订单卡在哪里？",
    "测试事务先锁住咖啡杯，再提交订单。选择橙色行，查看带行锁的查询占用了多少请求时间。",
    "db.select_for_update",
  ],
  [
    "tool",
    "工具选择",
    "这一步是谁选的？",
    "本轮未启用模型。Go 先读检查点，按规则选择工具，执行只读查询后保存一步。",
    "agent.plan",
  ],
  [
    "approve",
    "首次批准",
    "何时真正修改订单？",
    "买家批准取消后，任务与订单在同一事务内复核，更新库存、流水、事件和检查点。",
    "agent.commit.approve",
  ],
  [
    "replay",
    "重复批准",
    "第二次批准还会写库吗？",
    "相同决定已成功提交。读取已保存的终态就能返回，追踪里有重放标志，未进入审批写事务。",
    "agent.load",
  ],
] as const;

const labels: Record<string, [string, string]> = {
  "checkout.admission": [
    "申请名额",
    "拿齐整张购物车的名额才能进入数据库。本轮没有其他建单者占满名额。",
  ],
  "checkout.repository": [
    "建单仓储",
    "从申请数据库连接到事务提交和缓存失效。下方数据库步骤已包含在这段时间中。",
  ],
  "db.acquire": [
    "获取连接",
    "先向连接池借连接。连接池繁忙与数据库行锁等待应分开排查。",
  ],
  "db.batch": [
    "批量查询",
    "合并发送幂等锁和历史订单查询，避免相同请求重复扣库存。",
  ],
  "db.select_for_update": [
    "加锁查询",
    "FOR UPDATE 要求锁定查询结果。耗时包括网络、锁等待与读取，单靠这条记录无法精确分离锁等待。",
  ],
  "db.select": ["读取记录", "从数据库读取当前任务、订单或时间条件。"],
  "db.update": [
    "更新记录",
    "事务内部的状态更新，只有整个事务成功提交后才生效。",
  ],
  "db.insert": ["新增记录", "订单、流水与待发送事件由数据库事务一起保存。"],
  "db.other": [
    "其他操作",
    "包括开启与结束事务。采集时只保留操作类别，避免暴露原文。",
  ],
  "agent.load": [
    "读取检查点",
    "先核对任务归属和版本。重复审批读到一致的已完成结果后直接返回。",
  ],
  "agent.plan": [
    "决定工具",
    "本次来源为规则。真实模型只能从服务端允许的工具名中选择，推理期间不持有订单锁。",
  ],
  "agent.tool.inspect_order": [
    "核对订单",
    "基于已保存的订单快照检查状态。只读工具无法直接取消订单。",
  ],
  "agent.commit.step": [
    "保存检查点",
    "先锁任务行，再锁订单行，复核版本和快照后保存本步结果。",
  ],
  "agent.commit.approve": [
    "提交审批",
    "人已批准。事务再次核对商品、金额、状态和版本，通过后才执行取消操作。",
  ],
};
const describe = (name: string) =>
  labels[name] ?? [
    "HTTP 请求",
    "总耗时覆盖所有内部阶段。父级与子级时间重叠，不能全部相加。",
  ];
const elapsed = (us: number) =>
  us === 0 ? "< 1 µs" : us < 1000 ? us + " µs" : (us / 1000).toFixed(2) + " ms";

export function TraceLab() {
  const [scene, select] = useState(0);
  const [selected, focus] = useState<number | null>(null);
  const [key, , title, description, initial] = scenarios[scene];
  const spans = traces[key];
  const total = spans[0].duration;
  const current = selected ?? spans.findIndex((s) => s.name === initial);
  const active = spans[current];
  const writes = spans.filter(
    (s) => s.name === "db.update" || s.name === "db.insert",
  ).length;
  return (
    <section className="learn waves trace-lab">
      <div className="row">
        <a href="#diagnostics">← 订单性能诊断</a>
        <a href="#agent">Agent 任务 →</a>
      </div>
      <h1>请求追踪实验室</h1>
      <p>
        Trace 记录一次请求的执行过程。每一行是一个阶段，叫作
        Span。点击时间条查看它由谁调用、做了什么。
      </p>
      <div className="wave-tabs">
        {scenarios.map(([id, label], i) => (
          <button
            aria-pressed={i === scene}
            key={id}
            onClick={() => {
              select(i);
              focus(null);
            }}
          >
            {label}
          </button>
        ))}
      </div>
      <article className="wave-board">
        <div className="row">
          <h2>{title}</h2>
          <small>本机 Jaeger 记录 · 已脱敏</small>
        </div>
        <p>{description}</p>
        <div className="trace-stats">
          <div>
            <small>请求耗时</small>
            <b>{elapsed(total)}</b>
          </div>
          <div>
            <small>执行阶段</small>
            <b>{spans.length} 个</b>
          </div>
          <div>
            <small>插入与更新</small>
            <b>{writes} 次</b>
          </div>
        </div>
        <div className="trace-note" aria-live="polite">
          <strong>
            {describe(active.name)[0]} · {elapsed(active.duration)}
          </strong>
          <code>{active.name}</code>
          <p>{describe(active.name)[1]}</p>
          <small>
            {active.parent === null
              ? "请求入口"
              : "上级 · " + describe(spans[active.parent].name)[0]}
            　占请求 {((100 * active.duration) / total).toFixed(1)}%
          </small>
        </div>
        <div className="trace-axis">
          <span>调用阶段</span>
          <span>0 → {elapsed(total)}</span>
          <span>耗时</span>
        </div>
        {spans.map((s, i) => (
          <button
            key={key + i}
            className="trace-line"
            aria-pressed={current === i}
            onClick={() => focus(i)}
          >
            <span>
              {s.parent === null ? "" : s.parent === 0 ? "↳ " : "　↳ "}
              {describe(s.name)[0]}
              {s.slow ? " · 慢" : ""}
            </span>
            <i aria-hidden="true">
              <i
                className={s.slow ? "slow" : ""}
                style={{
                  left: (100 * s.start) / total + "%",
                  width: (100 * s.duration) / total + "%",
                }}
              />
            </i>
            <span>{elapsed(s.duration)}</span>
          </button>
        ))}
        <p>
          各场景使用独立时间轴。橙色标记达到 50 ms
          的数据库语句或批次。极短的时间条会放宽到可见宽度，具体用时看右侧。
        </p>
        <details>
          <summary>在自己的电脑上复现</summary>
          <p>
            以下命令会在隔离环境中创建一笔演示订单、执行三步规则检查、模拟买家批准取消，再重试相同的批准请求。仅用于本机实验。
          </p>
          <pre>
            make observe{"\n"}make trace-check{"\n"}make observe-down
          </pre>
          <p>
            第二步会打印四个本机追踪链接。查看后再执行最后一步，关闭临时环境并清空实验数据。
          </p>
          <a
            href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/tracing.md"
            target="_blank"
            rel="noreferrer"
          >
            阅读中文调用链与故障练习 ↗
          </a>
        </details>
      </article>
    </section>
  );
}
