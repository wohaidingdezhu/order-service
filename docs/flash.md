# 秒杀实验 · 拿到名额后，为什么还没有订单？

在[咖啡杯秒杀](https://wohaidingdezhu.github.io/order-service/#flash)点「申请抢购」，刷新页面，再点「消费消息并建单」。记住订单号，试一次「模拟重复投递」，在「我的订单」核对订单数量。切换另一买家，试试「模拟排队超时」。Pages 的流程由按钮驱动，数据保留在本机浏览器，不连接真实队列。

**先分清两种库存。** 活动名额控制每天允许多少人进入建单流程，咖啡杯实物库存由普通购物车和活动共享。假设 Alice 预占了最后一个活动名额，Bob 从购物车买走最后一个杯子，消费者检查实物库存后会结束 Alice 的申请并归还活动名额。不会凭空增加一只杯子。

## 本机运行

需要项目版本的 Go、Docker Compose 和 Node。在项目根目录打开两个终端。

```sh
# 终端一，初始化演示商品并启动 Go API 和活动队列消费者
make dev-flash
```

```sh
# 终端二，首次使用先安装依赖
cd web
npm ci
npm run dev
```

打开[本机活动页](http://127.0.0.1:5177/#flash)。本机消费者自动执行，浏览器每 2 秒查一次排队结果。关闭页面不会取消已提交的申请。普通的 make dev 没有启用活动依赖，活动入口会提示切换启动方式。若还想观察订单通知和积分，可另开终端运行 `make worker`。完成练习后停止开发进程，在根目录执行 `make compose-down`。

| 规则 | 本次实现 |
| --- | --- |
| 场次 | 北京时间每日一场，单品 GO-MUG，5 个活动名额，每人一份正式申请，每份 1 只 |
| 价格 | 服务端在锁住商品后读取售价，保存为订单价格快照，不叠加优惠券 |
| 过期 | 消费者开始处理时，申请已等待超过 2 分钟则结束。队列离线时要等处理恢复才会写入过期状态 |
| 失败 | 库存不足和超时会归还活动名额，当前买家保留本场终态。其他买家可申请 |
| 取消 | 建单后沿用普通订单的支付期限、取消和售后。取消会回补实物库存，已使用的当日活动资格保留 |

## 读一次真实的调用链

```mermaid
sequenceDiagram
    participant U as React
    participant A as Go API
    participant R as Redis
    participant D as PostgreSQL
    participant Q as RabbitMQ
    participant W as 消费者
    U->>A: 提交服务器返回的场次
    A->>R: Lua 限频并预占活动名额
    A->>D: 同场次同买家只保留一份申请
    D-->>U: 通过 API 返回 202 queued
    W->>D: 领取尚未结算的申请
    W->>Q: 只发送申请 UUID
    Q->>W: 投递消息
    W->>D: 锁申请与商品，提交业务结果
    W->>R: 确认或归还活动名额
    W->>D: 记录结算完成
    W->>Q: 手动 ACK
    U->>A: 查询当前买家的处理结果
```

| 顺序与源码 | 为什么在这里处理 | 输入和输出 |
| --- | --- | --- |
| [React](../web/src/FlashSale.tsx) → [本地代理](../web/serve.mjs) | 用户提交一次，其后只查询。代理负责演示账号换取凭证 | 场次 → 申请状态、投递次数和订单号 |
| [Controller](../internal/controller/restapi/v2/flash.go) | 读取已验证的买家身份，拒绝员工和额外参数 | 访问令牌和 JSON → Actor 与场次 |
| [UseCase](../internal/usecase/flash/service.go) | 校验日期，先限频再申请，失败时区分可重试和最终结果 | 当前场次、买家 → [申请实体](../internal/entity/flash.go) |
| [Redis](../internal/infrastructure/flash/seats.go) | Lua 在同一次执行中完成计数、清理过期占位、查重和预占 | 每场每位买家共享 1 秒计数窗口，最多提交 5 次。集合成员是买家，分数是到期秒数 |
| [仓储](../internal/repo/persistent/checkout/flash.go) → [迁移](../migrations/006_flash.up.sql) | 按场次串行化短事务，再检查配额和唯一约束。Redis 清空后仍受保护 | 申请行兼作待投递记录，写入成功后才返回已受理 |
| [消息管道](../internal/delivery/flash.go) → [通道](../internal/delivery/rabbit.go) | 领取后释放事务，再等待代理确认，发送与消费使用独立通道 | 持久化消息只含 UUID，格式错误或未知编号进入死信队列 |
| [订单事务](../internal/repo/persistent/checkout/checkout.go) | 锁定申请后再次核对实物库存。普通下单与活动复用相同的建单、库存、流水和事件写入逻辑 | 一笔订单或明确的失败终态，重复投递复用结果 |

### 什么时候可以确认消息？

发布确认表示 RabbitMQ 已接收消息。消费者 ACK 表示这一条投递已经处理完成。两者之间可能发生进程退出。每条申请有 30 秒领取租约，使用 `FOR UPDATE SKIP LOCKED` 跳过其他实例正在领取的行。租约过期后，尚未结算的申请可以再次发布。投递次数记录领取尝试，不代表库存扣减次数。

```go
// 简化自 Service.Consume。先提交订单，再处理跨系统的名额状态。
c, err := s.Store.FinishFlash(ctx, key)
if err != nil {
    return err // 让事务回滚，不确认消息
}
if err = s.Seats.Settle(ctx, c); err != nil {
    return err // 订单可能已经存在，下次只重做幂等结算
}
return s.Store.SettleFlash(ctx, key) // 成功后由消息管道 ACK
```

Redis 临时预占有效 150 秒，下一笔申请会清理过期成员。进程在写库前退出不会永久占位。成功时按买家更新有序集合，失败时按买家删除，重复执行不会多退名额。Redis 暂时不可用时拒绝新申请，仍可在已启用活动的服务上查库。Redis 清空后，部分超额请求可能穿过快速筛选到达数据库，数据库配额与实物库存仍分别校验。

## HTTP 接口

两个接口都使用[买家访问令牌](access.md)。身份、数量和价格由服务端决定。

| 请求 | 响应 |
| --- | --- |
| GET /v2/flash | 200，今日场次 round 和本人的 phase。初始状态 ready |
| POST /v2/flash，JSON 仅含 round，取上一步返回值 | 202 表示 queued，已有最终结果时返回 200。相同场次和买家重复提交不创建新申请 |
| GET /v2/flash，处理完成后 | ordered 含 order_id，sold_out 或 expired 没有订单号 |
| 提交失败 | 403 无权操作，409 场次变化或名额已满，429 频率过高，503 活动服务未启用或 Redis 不可用 |

不要把 202 当成建单成功。网络中断时先查询，收到 429 至少等 1 秒再操作。北京时间跨日后接口读取新场次，之前的成交记录可在「我的订单」查看。

## 验证与练习

在根目录执行 `make flash-test`。测试使用独立数据库 schema、随机 Redis 前缀和独立 RabbitMQ 队列。[测试源码](../integration-test/flash_test.go) 中可以逐段打断点。

| 测试 | 注入条件 | 验收标准 |
| --- | --- | --- |
| TestFlashCapacity | 128 个不同买家通过两套服务实例并发调用 Join，清除本轮 Redis 占位后再提交 | 5 个获准，123 个满额。第 6 笔申请被数据库拒绝。逐笔消费后实物余量为 0，流水和事件各 5 条 |
| TestFlashHTTPAndRecovery | 模拟发布确认丢失，在写库后关闭未 ACK 的真实消费通道，再让租约到期 | 重投与重新发布后共 1 单、1 条流水、1 条事件 |
| TestFlashCompensation | 库存为零、积压过期、限频、Redis 断开 | 失败不建单，重复补偿不增加名额，查询仍可用 |
| TestFlashWorkerRestart | 先提交申请，再启动真实消费循环，完成后取消订单并重试 | 自动处理积压，无二次建单，实物库存回补一次 |
| TestFlashTwoFailureBoundaries | 在写终态时触发数据库约束，再模拟提交后 Redis 不可用 | 前者整笔回滚，后者保留订单，恢复结算后不再被领取 |

128 人测试验证业务层并发正确性，使用真实数据库和 Redis，消费阶段由测试逐笔调用。消息恢复另用真实 RabbitMQ 验证。这里没有测量公网吞吐量。练习时先预测每次故障后订单数、活动占位和实物库存应该分别是多少，再用测试断言核对。
