# 多商品订单的调用链

| 位置 | 为什么存在、什么时候调用 | 输入和输出 |
| --- | --- | --- |
| [React](../web/src/main.tsx) | 在用户点击提交订单时收集商品，保存一次购买的幂等键 | 购物车 → SKU 和数量列表、券码、请求编号 |
| [本地代理](../web/serve.mjs) | 本机开发时转换演示身份，令牌只在 Node 进程中读取 | 账号 → Go 请求头。Pages 直接走 [浏览器模拟](../web/src/store.mjs) |
| [Gin 中间件](../internal/controller/restapi/v1/router.go) | 请求进入时分配请求编号，校验身份，施加超时 | Bearer 凭证 → 上下文中的 Actor |
| [Controller](../internal/controller/restapi/v2/router.go) | 解析 JSON、限制请求体大小和未知字段 | HTTP → Basket，最后映射为 HTTP 响应 |
| [UseCase](../internal/usecase/checkout/checkout.go) | 检查数量、SKU、券码和重复行，统一锁的获取顺序 | Basket → 已排序的商品行 |
| [Repository](../internal/repo/persistent/checkout/checkout.go) | 建单时在事务中锁商品、取单价、计算金额；操作订单时先锁订单 | 读写数据库，返回 Checkout |
| [Domain](../internal/entity/checkout.go) | 支付等动作在取得订单锁之后调用 Next，避免用旧状态判断 | 订单、动作、是否到期 → 新状态或拒绝 |
| [PostgreSQL](../migrations/002_checkout.up.sql) | 同一事务提交或回滚 | 订单、库存、流水和 Outbox 事件 |

## 满减券与结算金额

服务端按下单时的单价计算并保存明细。商品合计满 100 元可用 SAVE10，每单减 10 元。下面的咖啡杯和手册合计 2 × 29.90 + 59.00 = 118.80 元，减免后实付 108.80 元。代码用整数分表示金额。

## 支付期限与超时关单

从提交订单起，买家有 15 分钟完成付款。一直没有付钱的订单会自动关闭，预留的商品重新可买。即使定时任务还没扫描这笔订单，支付接口也会检查截止时间。

## 取消订单和释放库存

下单后商品被临时占用。买家改变主意时，可以在「我的订单」撤回待支付订单。取消成功后释放库存，重复操作不会多加库存。已经付款就不能按待支付订单取消。

## 本地复现

启动 make dev 后，在另一个项目终端执行以下命令。用相同 key 重发 curl 可复现 201 → 200，期望 total_cents 为 10880。重复请求不会再扣库存。

```bash
source .env
# v2 使用访问令牌，先用原始凭证换取。不要打印或分享响应。
access=$(curl -fsS -X POST -H "Authorization: Bearer $ALICE_TOKEN" "http://$HTTP_ADDR/v2/session" | node -pe 'JSON.parse(require("fs").readFileSync(0,"utf8")).access_token')
key=$(openssl rand -hex 12)
curl -i "http://$HTTP_ADDR/v2/orders" \
  -H "Authorization: Bearer $access" \
  -H "Idempotency-Key: $key" \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"sku":"GO-MUG","quantity":2},{"sku":"GO-BOOK","quantity":1}],"coupon":"SAVE10"}'
```

购物车允许 1 到 20 个不同 SKU，每项 1 到 100 件。SAVE10 是满 100 减 10 元的演示优惠，不限使用次数。GET /v2/orders 支持 status、before 和 limit，每页 1 到 50 条。浏览器每页 10 条。counts 统计当前用户的所有状态，各行 events 只返回这张订单的流水。使用 next_before 作为下一页 before，0 表示结束。第一版的单商品订单单独存储，两个版本共享商品库存。

POST /v2/orders/{id}/{action} 不需要请求体。动作按以下顺序操作。

| 动作 | 前置状态 | 新状态 | 库存变化 |
| --- | --- | --- | --- |
| 创建订单 | 无 | pending | 预扣 |
| cancel 或超时 | pending | cancelled 或 expired | 全部返还 |
| pay | pending | paid | 无 |
| ship | paid | shipped | 无 |
| receive | shipped | completed | 无 |
| return | completed | returning | 无 |
| refund | returning | refunded | 全部返还 |

Go 进程每 10 秒扫描到期订单，支付也会在持锁后检查 15 分钟期限。Pages 在浏览器读取或操作时处理过期。超时后以响应中的 status 为准。支付由买家模拟，发货和退款分别由[商户、客服](access.md)模拟，仅支持整单退货，不涉及真实商户回调。

## 对账

运行 [对账 SQL](reconcile.sql)，预期差异为 0 行。这里只核对 v2 每张订单的库存净变动，不包含单商品教学订单或人工入库。

```bash
docker compose exec -T db psql -U orders -d orders < docs/reconcile.sql
```

事件先写入 order_outbox，当前不要求消息代理在线。投递成功后才应记录 sent_at。若发送后、记录前崩溃，服务可能再次发送同一事件。[消息处理器](delivery.md) 用 event_id 做消费去重，并让去重记录和积分流水一起提交。
