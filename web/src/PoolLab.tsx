import { useState } from "react";
import samples from "./isolation.json";
import { medianBookMs, poolSnapshot } from "./isolation.mjs";

const before = medianBookMs(samples.before);
const after = medianBookMs(samples.after);

export function PoolLab() {
  const [requests, setRequests] = useState(128);
  const [isolated, setIsolated] = useState(false);
  const [buy, setBuy] = useState(false);
  const { hot, free, waiting, rejected } = poolSnapshot(requests, isolated);
  const placed = buy && free > 0;
  return (
    <>
      <article className="wave-board">
        <h2>抢杯子的人多了，买书也要等吗？</h2>
        <p>
          数据库连接池能同时借出 12 条连接。实验先借 1
          条锁住咖啡杯库存，再让一批人抢杯子。试着单独买一本书。
        </p>
        <div className="row">
          <label>
            抢购人数
            <select
              value={requests}
              onChange={(e) => setRequests(Number(e.target.value))}
            >
              {[2, 10, 11, 128, 512, 600].map((n) => (
                <option key={n}>{n}</option>
              ))}
            </select>
          </label>
          <div className="wave-switch">
            {["隔离前", "隔离后"].map((name, i) => (
              <button
                key={name}
                aria-pressed={isolated === !!i}
                onClick={() => setIsolated(!!i)}
              >
                {name}
              </button>
            ))}
          </div>
        </div>
        <div className="wave-figure" aria-live="polite">
          <div className="row">
            <b>连接池快照</b>
            <small>已借出 {12 - free + Number(placed)} / 12</small>
          </div>
          <div className="pool-grid">
            {Array.from({ length: 12 }, (_, i) => {
              const label =
                i === 0
                  ? "锁库存"
                  : i <= hot
                    ? "抢杯"
                    : placed && i === hot + 1
                      ? "买书"
                      : "空闲";
              return (
                <span key={i} data-state={label}>
                  {label}
                </span>
              );
            })}
          </div>
          <div className="wave-counters">
            <div>
              <small>占连接等杯</small>
              <b>{hot}</b>
            </div>
            <div>
              <small>{isolated ? "在 Go 排队" : "等连接"}</small>
              <b>{waiting}</b>
            </div>
            <div>
              <small>拒绝抢购</small>
              <b>{rejected}</b>
            </div>
          </div>
        </div>
        <div className="row">
          <button className="primary" onClick={() => setBuy(!buy)}>
            {buy ? "撤回模拟" : "试买一本书"}
          </button>
          <span role="status">
            {!buy
              ? "交互模拟"
              : placed
                ? "买书能立即借到连接"
                : "买书也在等连接"}
          </span>
        </div>
        <p className="wave-note">
          {isolated
            ? "同一商品最多 3 笔建单进入数据库。等杯子的订单先在 Go 里排队，买书可以直接借用空闲连接。"
            : "每个抢购请求先借连接，再等库存行锁。人数达到 11 时，即使书有库存也要等。"}
          {rejected > 0 &&
            " 排队上限为 512，超出的抢购请求收到 503。至少等 1 秒后再用原编号重试。"}
        </p>
      </article>
      <article className="wave-bench">
        <div className="row">
          <h2>买书耗时</h2>
          <small>128 人抢杯 · 5 轮中位数</small>
        </div>
        {[before, after].map((ms, i) => (
          <div key={i} className="wave-bar">
            <span>{i ? "隔离后" : "隔离前"}</span>
            <div>
              <i style={{ width: (ms / before) * 100 + "%" }} />
            </div>
            <b>{ms.toFixed(2)} ms</b>
          </div>
        ))}
        <p>
          本机 PostgreSQL 实测。买书请求发出后，杯子继续锁定约 250 毫秒。隔离后
          5 轮都在解锁前买到了书，杯子每轮仍只售出 5 只。
        </p>
        <details>
          <summary>查看每轮记录</summary>
          <table className="pool-samples">
            <thead>
              <tr>
                <th>轮次</th>
                <th>隔离前</th>
                <th>隔离后</th>
              </tr>
            </thead>
            <tbody>
              {samples.before.map((r, i) => (
                <tr key={i}>
                  <td>{i + 1}</td>
                  {[r, samples.after[i]].map((v, j) => (
                    <td key={j}>
                      {v.bookMs.toFixed(2)} ms
                      <br />
                      <small>占用 {v.used} 条</small>
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          <p>连接数在发出买书请求前采样，含 1 条实验连接。</p>
        </details>
        <h3>如果一本书和一个杯子一起买呢？</h3>
        <p>
          必须同时拿到两个商品的名额。只要杯子的名额用完，整单先排队，不占用书的名额。所有商品合计最多同时处理
          8 笔建单。
        </p>
        <pre>
          <code>{`// 合并重复请求之后，开启事务之前
if err := s.gate.enter(ctx, b.Items); err != nil {
    return entity.Checkout{}, err
}
// 成功、回滚或异常退出都要归还
defer s.gate.leave(b.Items)`}</code>
        </pre>
        <p>
          常见错误是让等待中的请求先开启事务。这样排队时仍然占着连接。在项目根目录执行{" "}
          <code>make isolation-test</code> 复现。
        </p>
        <div className="row">
          <a href="https://github.com/wohaidingdezhu/order-service/blob/main/internal/usecase/checkout/admission.go">
            阅读实现 ↗
          </a>
          <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/isolation.md">
            评测方法与练习 ↗
          </a>
        </div>
      </article>
    </>
  );
}
