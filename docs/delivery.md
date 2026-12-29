# 一笔订单为什么只记一次积分

先在 [学习地图](https://wohaidingdezhu.github.io/order-service/#learn) 找到“消息实验”，依次点发送、消费并断线、重投。观察队列里有几条消息，再看积分流水。队列为 0 既可能是还没发送，也可能是已经处理完，核对结果要看同一个事件编号。

## 从浏览器走到真实队列

在三个终端分别进入项目根目录。前两个终端启动 API 和商店，暂时让第三个终端空着。

1. 执行 `make dev`，看到“订单服务启动”。
2. 执行 `cd web && npm ci && npm run dev`，打开 http://127.0.0.1:5177/ 。买 2 只杯子和 1 本书，勾选优惠券。完成模拟支付，到商户工作台发货，再回到买家确认收货，展开订单记录。没有 Worker 时，应该看到“等待投递”。
3. 在第三个终端执行 `make worker`。这会启动本项目的 RabbitMQ 并处理包括旧订单在内的待投递事件。等终端出现“处理通知”后刷新订单，实付 108.80 元的订单会获得 108 分。申请退货并在客服工作台模拟退款，再刷新后该单净积分应为 0。

## 收货积分与退款扣回

演示按实付金额每满 1 元积 1 分，确认收货才入账。退货申请不会提前扣分。退款后扣回整单原积分。只在本站写入通知和积分记录，不给外部用户发送消息。

## 按调用顺序看代码

| 阶段 | 数据如何传递 | 失败后发生什么 |
| --- | --- | --- |
| [record](../internal/repo/persistent/checkout/checkout.go) | 状态和事件写入同一个 PostgreSQL 事务 | 回滚后两者都不存在 |
| [RelayOne](../internal/delivery/outbox.go) | 短事务领取一条事件，发送随机 message_id | 15 秒租约到期后重新领取。同一订单较早的事件先发送 |
| [Publisher](../internal/delivery/rabbit.go) | 向持久队列发送持久消息，检查路由和发布确认 | 未路由或未确认不标记 sent_at，稍后重试 |
| [Receive](../internal/delivery/outbox.go) | 按 message_id 在订单库取事件与实付金额，以 event_id 为主键插入积分流水 | 重投时主键冲突，跳过重复入账 |
| [Handle](../internal/delivery/rabbit.go) | 数据库操作成功后回复 ACK | 数据库错误断开重连，未确认消息重新入队。非法或未知消息进入 shiwu.order-events.v1.dead |

### 亲自验证故障

运行 `make mq-test`，在随机队列和隔离数据库 schema 中执行[故障回归](../integration-test/delivery_test.go)。测试让同一条收货事件经历一次正常消费、一次未 ACK 重投、一次发送状态未写回引起的重投。检查流水只有一条，再核对退款后的净积分。测试还会向不存在的路由发送消息，验证系统不会把路由失败误报成成功。

查看本地真实记录可运行以下只读命令。

```bash
docker compose exec -T db psql -U orders -d orders <<'SQL'
SELECT o.checkout_id, o.event_id, o.status, o.attempts, o.sent_at,
       r.received_at, r.points
FROM order_outbox o LEFT JOIN order_receipts r USING(event_id)
ORDER BY event_id DESC LIMIT 12;
SQL
```

常见误解是把代理确认当成业务完成。sent_at 表示发送方已记录代理确认，received_at 表示应用业务已入账。两次写入可能先后交错。发送次数只统计转发器领取次数，代理内部重新投递不增加它。

这是单机学习配置，默认使用 127.0.0.1 端口 15679 和独立的 .env.mq。停止三个终端后执行 `make compose-down`，保留数据卷。不要覆盖已有凭证。生产环境还需高可用、积压告警和死信人工审核。这里用一个收件表承载站内通知和积分，两者共用订单库，未拆成独立服务。
