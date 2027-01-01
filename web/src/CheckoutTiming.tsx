import { useState } from "react";
import measurements from "./admission.json";
import { median } from "./diagnostics.mjs";

type Pair = { percentile: number; admissionMS: number; repositoryMS: number };

export function CheckoutTiming({ pairs }: { pairs: Pair[] }) {
  const [index, choose] = useState(1);
  const { admissionMS, repositoryMS, percentile } = pairs[index];
  const total = admissionMS + repositoryMS;
  const share = total > 0 ? (100 * admissionMS) / total : 0;
  return (
    <section className="checkout-time">
      <div className="row">
        <b>一笔订单的两段耗时</b>
        <div
          className="wave-switch"
          role="group"
          aria-label="按两段总耗时选订单"
        >
          {pairs.map(({ percentile: p }, i) => (
            <button
              key={p}
              aria-pressed={index === i}
              onClick={() => choose(i)}
            >
              P{p}
            </button>
          ))}
        </div>
      </div>
      <p>
        按准入和仓储的总耗时排序，取排在第 {percentile}%
        位置的一笔订单。下图两段来自同一笔请求。
      </p>
      <div className="time-track" aria-hidden="true">
        <i style={{ width: share + "%" }} />
      </div>
      <div className="time-values">
        <div>
          <small>申请建单名额</small>
          <b>{admissionMS.toFixed(2)} ms</b>
        </div>
        <div>
          <small>执行仓储操作</small>
          <b>{repositoryMS.toFixed(2)} ms</b>
        </div>
      </div>
      <p className="time-note">
        两段合计 <strong>{total.toFixed(2)} ms</strong>，准入占{" "}
        {share.toFixed(1)}%。
        {admissionMS > repositoryMS
          ? "先看热门商品名额是否紧张，也要检查前面的事务是否长期占位。"
          : "先检查等连接、等行锁和执行 SQL 的耗时。"}{" "}
      </p>
      <details>
        <summary>为什么不能把两个 P95 相加？</summary>
        <p>
          设甲排队 100 ms、写库 1 ms，乙排队 1 ms、写库 90
          ms。单看两列，最慢的分别是 100 和 90，但两笔总耗时只有 101 和 91
          ms。分开取值会拼出一笔不存在的 190 ms 订单。
        </p>
        <p>
          准入从申请名额计到获准，包含互斥锁、检查和排队。仓储从获准计到建单操作返回。下方
          HTTP P95 还包含网络、鉴权、编解码等开销，排序后可能选中另一笔订单。
        </p>
      </details>
    </section>
  );
}

export function AdmissionLab() {
  const [index, pick] = useState(2);
  const sample = measurements[index];
  const before = median(sample.before),
    after = median(sample.after);
  const [released, release] = useState(false);
  return (
    <article className="wave-bench admission-lab">
      <div className="row">
        <h2>归还一个名额，要检查几个人？</h2>
        <small>Go 队列实验</small>
      </div>
      <p>
        同一款咖啡杯最多允许 3
        笔订单同时进入仓储。现在已经满员，下面的人也都只买杯子。选一个队伍长度，再试着放行。
      </p>
      <div className="wave-switch" role="group" aria-label="选择排队人数">
        {measurements.map(({ waiting }, i) => (
          <button
            key={waiting}
            aria-pressed={index === i}
            onClick={() => {
              pick(i);
              release(false);
            }}
          >
            {waiting} 人
          </button>
        ))}
      </div>
      <div className="admission-line" aria-live="polite">
        <strong>{released ? "队首已放行" : "3 笔执行中"}</strong>
        <span aria-hidden="true">←</span>
        <b>还在等 {sample.waiting - Number(released)} 人</b>
      </div>
      <button className="admission-next" onClick={() => release(!released)}>
        {released ? "重置队列" : "归还一个名额"}
      </button>
      {released && (
        <p role="status">
          完整扫描检查 {sample.waiting} 张票，新算法检查 1
          张。队首拿到名额后，同一商品又满了。
          {sample.waiting > 1
            ? "后面的人仍需等下一次归还。"
            : "这一轮两种方法都只需检查一次。"}
        </p>
      )}
      <div className="time-values">
        <div>
          <small>完整扫描</small>
          <b>{before.toFixed(2)} ns</b>
        </div>
        <div>
          <small>按可用名额停止</small>
          <b>{after.toFixed(2)} ns</b>
        </div>
      </div>
      <p>
        实测五轮中位数，包含一次归还、唤醒和补入新票，单位是纳秒。只测 Go
        内存队列，不含网络与 SQL。
      </p>
      <details>
        <summary>同时归还杯子和书的名额呢？</summary>
        <p>
          如果两种商品之前都满了，归还一张混合订单可以让两张单品票同时获准。只要还有可能放行的名额，就继续按顺序找能一次拿齐所有商品的订单。全局名额也已满时，最多放行一张。
        </p>
        <a
          href="https://github.com/wohaidingdezhu/order-service/blob/main/internal/usecase/checkout/admission.go"
          target="_blank"
          rel="noreferrer"
        >
          阅读放行逻辑 ↗
        </a>
      </details>
    </article>
  );
}
