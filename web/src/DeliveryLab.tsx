import { useState } from "react";

// 只演示一次订单收货，两次投递共用同一个事件编号，不写入商店订单。
export function DeliveryLab() {
  const [phase, advance] = useState(0);
  const steps = [
    [
      "发送事件",
      "订单已完成，事件 #42 还在数据库里。此时队列是空的，积分还没到账。",
    ],
    [
      "消费并断线",
      "RabbitMQ 已确认收到事件 #42。消息仍在队列里，消费者还没有处理。",
    ],
    [
      "重投同一事件",
      "消费者已入账，发出 ACK 前断线。RabbitMQ 把未确认的消息重新放回队列。猜猜再处理一次会有多少积分？",
    ],
    [
      "重新实验",
      "事件 #42 的流水已存在。数据库跳过重复插入，消费者回复 ACK，最终只增加 108 分。",
    ],
  ];
  const [button, text] = steps[phase];
  return (
    <article className="lesson">
      <h2>消息实验 · 重投会多发积分吗？</h2>
      <p>
        模拟收货一笔实付 108.80 元的订单。每满 1 元积 1 分，实验不改变你的订单。
      </p>
      <div className="trace" aria-live="polite">
        <div>
          <small>订单事件 #42</small>
          {phase === 0 ? "等待投递" : "发送已确认"}
        </div>
        <div>
          <small>队列等待数</small>
          {phase === 1 || phase === 2 ? 1 : 0} 条
        </div>
        <div>
          <small>积分流水</small>
          {phase < 2 ? "0 条 · 0 分" : "1 条 · +108 分"}
        </div>
      </div>
      <p aria-live="polite">
        {phase + 1} / 4　{text}
      </p>
      <div className="row">
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/delivery.md">
          本机运行 make mq-test ↗
        </a>
        <button
          className="primary"
          onClick={() => advance((phase + 1) % steps.length)}
        >
          {button}
        </button>
      </div>
    </article>
  );
}
