import { useEffect, useState, useRef } from "react";
import { Art } from "./art";
import { api, demo } from "./store.mjs";

declare const __LOCAL__: boolean;
const client = __LOCAL__ ? api : demo;
const text = {
  ready: "等待申请",
  queued: "名额已预占，等待建单",
  ordered: "已生成订单",
  expired: "排队超时，本次未建单",
  sold_out: "实物库存不足，本次未建单",
};
type Claim = {
  round: string;
  phase: keyof typeof text;
  order_id?: number;
  attempts: number;
};

export function FlashSale({ user, price }: { user: string; price?: number }) {
  const [claim, save] = useState<Claim>();
  const [error, fail] = useState("");
  const [busy, lock] = useState(false);
  const [replayed, setReplay] = useState(false);
  const version = useRef(0);
  const phase = claim?.phase;
  const queued = phase === "queued";
  const ordered = phase === "ordered";
  const failed = phase === "expired" || phase === "sold_out";

  async function run(action = "status") {
    const id = ++version.current;
    lock(true);
    try {
      const body =
        action === "status"
          ? null
          : { round: claim?.round, ...(action === "join" ? {} : { action }) };
      const result = await client(user, "/flash", body, "");
      if (id !== version.current) return;
      save(result);
      setReplay(action === "replay");
      fail("");
    } catch (e) {
      if (id === version.current)
        fail(e instanceof Error ? e.message : "查询失败，请刷新申请");
    } finally {
      if (id === version.current) lock(false);
    }
  }
  useEffect(() => {
    void run();
    return () => {
      version.current++;
    };
  }, [user]);
  // 本机只轮询结果，不自动重发购买请求。页面离开后停止查询。
  useEffect(() => {
    if (!__LOCAL__ || !queued || busy || error) return;
    const timer = setTimeout(() => void run(), 2000);
    return () => clearTimeout(timer);
  }, [queued, busy, error]);
  const steps = [
    [
      "Redis · 预占名额",
      "同一买家重复申请只占一个名额。每位买家跨实例共用每秒 5 次提交额度。",
    ],
    [
      "RabbitMQ · 等待消费",
      "申请先写入数据库，消息只传申请编号。消费者暂时离线时，刷新仍能找到申请。",
    ],
    [
      "PostgreSQL · 核对库存",
      failed
        ? "本次没有生成订单，释放活动名额。"
        : "锁定商品后再次查库存。订单、扣减、流水和任务结果一起提交。",
    ],
  ];
  return (
    <section className="learn waves flash">
      <div className="row">
        <a href="#concurrency">← 高并发实验室</a>
        <a href="#orders">我的订单 →</a>
      </div>
      <h1>咖啡杯秒杀</h1>
      <p>
        {__LOCAL__
          ? "本机服务 · 自动消费消息，排队期间每 2 秒查询一次。"
          : "浏览器模拟 · 手动推进消息，刷新保留进度。仅写入本机演示订单。"}
      </p>
      <article className="wave-board">
        <div className="flash-product">
          <Art sku="GO-MUG" />
          <div>
            <small>{claim?.round || "今日场"} · 北京时间</small>
            <h2>暖阳黄咖啡杯</h2>
            <b>
              {price ? "¥" + (price / 100).toFixed(2) + " · " : ""}每日 5 个名额
            </b>
            <p>每人限 1 单 · 350 ml</p>
          </div>
        </div>
        <div className="row flash-result" role="status">
          <b>
            {claim
              ? text[claim.phase]
              : error
                ? "暂时无法查询"
                : "正在查询申请"}
            {ordered ? " #" + claim?.order_id : ""}
          </b>
          {claim && <small>投递尝试 {claim.attempts} 次</small>}
        </div>
        {error && <p role="alert">{error}</p>}
        {replayed && <p role="status">已复用原订单，库存未再次扣减。</p>}
        <div className="row flash-actions">
          {phase === "ready" && (
            <button
              disabled={busy}
              className="primary"
              onClick={() => run("join")}
            >
              申请抢购
            </button>
          )}
          {queued && !__LOCAL__ && (
            <>
              <button
                className="primary"
                disabled={busy}
                onClick={() => run("consume")}
              >
                消费消息并建单
              </button>
              <button
                className="secondary"
                disabled={busy}
                onClick={() => run("expire")}
              >
                模拟排队超时
              </button>
            </>
          )}
          {ordered && (
            <a className="desk-link" href="#orders">
              查看我的订单 →
            </a>
          )}
          {ordered && !__LOCAL__ && (
            <button
              className="secondary"
              disabled={busy}
              onClick={() => run("replay")}
            >
              模拟重复投递
            </button>
          )}
          <button disabled={busy} onClick={() => run()}>
            刷新申请
          </button>
        </div>
        <p className="wave-note">
          {queued
            ? "预占成功只代表进入队列。超过 2 分钟才处理的申请会过期。"
            : failed
              ? "本场申请已结束。可以切换买家体验另一种结果。"
              : "与普通订单共享实物库存，按建单时的商品价格结算。取消后归还实物库存，保留当日参与记录。"}
        </p>
      </article>
      <article className="wave-bench">
        <h2>一笔申请经过哪三步？</h2>
        <ol className="flash-steps">
          {steps.map(([title, desc], i) => (
            <li
              key={title}
              className={
                !claim || phase === "ready"
                  ? ""
                  : queued && i === 2
                    ? ""
                    : "lit"
              }
            >
              <b>{title}</b>
              <p>{desc}</p>
            </li>
          ))}
        </ol>
        <details>
          <summary>查看 128 位买家的并发测试</summary>
          <p>
            本机测试让 128 位买家通过两个 Redis 客户端争抢 5 个名额。5
            人获得名额并建单，123 人收到满额提示。清空本轮 Redis 记录后，第 6
            单仍被数据库拦截。
          </p>
          <pre>
            <code>{`// 先提交订单事务，再确认或归还名额
c, err := s.Store.FinishFlash(ctx, key)
if err != nil { return err }
if err = s.Seats.Settle(ctx, c); err != nil {
    return err // 不确认消息，等待再次投递
}`}</code>
          </pre>
          <p>
            常见错误是收到消息就确认。若写库前退出，任务可能丢失。执行{" "}
            <code>make flash-test</code> 验证重投和补偿。
          </p>
        </details>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/flash.md">
          阅读调用链与故障练习 ↗
        </a>
      </article>
    </section>
  );
}
