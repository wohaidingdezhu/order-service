# 一笔订单里的身份与权限

先在[学习地图](https://wohaidingdezhu.github.io/order-service/#learn)找到权限实验。选买家发货，预期 403。换商户后预期 200，再让令牌过期，预期 401。刷新令牌只恢复原身份，买家刷新多少次也不能发货。

## 走一遍业务

1. 用 Alice 买两只咖啡杯和一本手册，使用优惠券。模拟支付后记下订单号，点击「去商户发货」。
2. 在[商户工作台](https://wohaidingdezhu.github.io/order-service/#merchant)核对相同订单号，点击模拟发货并确认。返回我的订单，确认收货，申请退货。
3. 在[客服工作台](https://wohaidingdezhu.github.io/order-service/#support)找到这笔订单，确认模拟退款。返回我的订单，展开记录。六条事件依次来自买家、买家、商户、买家、买家、客服。升级前已经存在的事件没有操作角色。
4. 换 Bob，买家订单里不应出现 Alice 的订单。工作台代表单一店铺，显示全店对应状态中订单编号最小的 20 笔。处理后刷新补位。

| 身份 | 能做什么 | 服务端限制 |
| --- | --- | --- |
| 买家 | 下单、列出本人订单、模拟支付、取消、收货、申请退货 | 先检查角色，再用 owner_id 与订单编号一起查库 |
| 商户 | 查待发货任务、模拟发货 | 仅处理 paid，重试已发货请求不会再写事件 |
| 客服 | 查退货中任务、模拟退款 | 仅处理 returning，重试已退款请求不会再次回补 |
| 定时任务 | 关闭超时订单 | 内部调用，外部无法申请该身份 |

## 跟着一次发货读代码

1. [本机代理](../web/serve.mjs)把演示身份映射到单独凭证，[会话客户端](../web/session.mjs)在 Node 内存中管理访问和刷新令牌。同一身份的并发请求共用一次换取。浏览器不会收到令牌。
2. [Gin 认证](../internal/controller/restapi/v1/session.go)接收 Bearer 凭证。登录时从服务器配置确定身份。后续请求验证 JWT 并检查会话，把 Actor 写进 Gin 上下文。
3. [控制器](../internal/controller/restapi/v2/router.go)只传入已验证身份、订单号和路由动作。[业务层](../internal/usecase/checkout/checkout.go)按[角色权限表](../internal/entity/access.go)判断该身份能否发货。前端隐藏按钮只能改善体验，直接调用接口同样要检查权限。
4. [仓储](../internal/repo/persistent/checkout/checkout.go)按可见范围加行锁，[状态机](../internal/entity/checkout.go)检查迁移。状态与操作角色同时写入订单和事件表。角色不符返回 403，超出可见范围返回 404。工作台不返回账号、幂等键和优惠券。

## 本机接口

在项目根目录运行 `make dev` 或 `make dev-cache`。原有 .env 保留，另生成 .env.staff。登录凭证与会话令牌都只供本机使用。v1 继续接受买家原始凭证，v2 业务请求必须先换取短期 JWT。

| 请求 | Bearer 携带的值 | 成功响应 |
| --- | --- | --- |
| POST /v2/session | 账号初始凭证 | 201，access_token、refresh_token、expires_at 和 role |
| POST /v2/session/refresh | 当前刷新令牌 | 200，返回新的一对令牌，旧的一对立即失效 |
| DELETE /v2/session | 当前访问令牌 | 204，撤销该会话 |
| GET /v2/tasks | 商户或客服访问令牌 | 200，items 中只含订单编号、商品快照、金额与状态 |
| POST /v2/orders/{id}/ship | 商户访问令牌 | 200，订单编号与 shipped |
| POST /v2/orders/{id}/refund | 客服访问令牌 | 200，订单编号与 refunded |

[会话管理器](../internal/session/session.go)限制访问令牌有效期为 5 分钟，会话最长 8 小时，最多 1024 个并发会话。每次验证会检查签名、签发方、受众、期限和当前令牌编号。刷新时在同一把互斥锁里核对旧摘要、生成新凭证并更新会话。只保存刷新令牌摘要，减少明文长期驻留。

```bash
go test -race -v ./internal/session
make integration-all
```

第一条命令验证过期、撤销和并发刷新。第二条命令在独立 schema 运行[权限测试](../integration-test/access_test.go)，包括伪造角色头、跨买家操作和 8 次并发退款。预期只有一次库存回补、6 条订单事件。想跟踪错误时，在 Actor.Allows 和 Store.Change 分别设断点，用买家身份请求发货，应该只进入前一个断点。

**适用范围**　Pages 是浏览器模拟。Go 和本机代理为单机教学环境，所有本机使用者均可主动模拟员工。会话与签名密钥随 Go 进程重启而失效，本机代理持有初始凭证，能重新换取会话。请勿将代理暴露到公网。生产环境还需要真实身份提供方、独立员工账户、按店铺分区的授权、共享会话存储、密钥管理与登录限流。
