# 跟一次请求读源码

## 先弄懂“买两本书”

把两本书放到收银台时，商品编号是 GO-BOOK，购买数量是 2。服务端从商品表取单价 5900 分，写入订单时保存这次成交单价。以后商品改价，历史订单仍是 11800 分。

先按 README 启动两个终端。初次阅读只跟踪下表中的 5 处，遇到导入和日志可以先跳过。

| 顺序 | 打开文件并找函数 | 自己验证 |
| --- | --- | --- |
| 1 | [客户端 run](../cmd/demo/main.go) | 找到相同的 key 被用于两次请求的位置 |
| 2 | [路由 New 和 authenticate](../internal/controller/restapi/v1/router.go) | POST /v1/orders 对应哪个方法？owner 从哪里来？ |
| 3 | [接口 place](../internal/controller/restapi/v1/order.go) | 确认 sku 和 quantity 从 JSON 变成 Go 字段。订单创建成功与重试的状态码有什么不同？ |
| 4 | [用例 Place](../internal/usecase/order/order.go) | 输入 0 本会在哪一行返回？是否访问数据库？ |
| 5 | [仓储 Reserve 和 replay](../internal/repo/persistent/order/order.go) | 第一次经过 UPDATE，第二次走 replay。两个分支最后返回同一个 ID |

要看程序如何启动，从 [main](../cmd/app/main.go) 进入 [app.Run](../internal/app/app.go)。它创建 pgx 连接池，将仓储传给业务层，再把业务层交给 Gin。业务层只依赖 [repo.Orders 接口](../internal/repo/contracts.go)，不需要知道数据库连接方式。

**GoLand 断点练习**。先用 `make integration` 启动数据库。在 GoLand 打开项目的 Terminal，使用 `make dev` 完成初始化后停止 API。为 cmd/app 创建 Go Build 配置，工作目录选项目根目录。设置与 .env 一致的 ALICE_TOKEN、BOB_TOKEN、HTTP_ADDR，以及使用实际密码和端口的 DATABASE_URL，格式见 [Makefile](../Makefile)。配置仅保存在本机。给 Reserve 函数中的 INSERT 和 UPDATE 各加一个断点。Debug 启动后执行 `make demo`。请求默认 4 秒超时，长时间单步建议改用下面的实体测试。

更简单的练习是在 [TestTransition](../internal/entity/order_test.go) 左侧点击 Debug，不需要数据库。观察第一次取消时 changed 为 true，再次取消时为 false。

## 用 SQL 对照订单与库存

在项目目录运行以下只读查询。表结构见 [迁移脚本](../migrations/001_orders.up.sql)。

```bash
docker compose exec -T db psql -U orders -d orders <<'SQL'
SELECT sku, price_cents, stock FROM products ORDER BY sku;
SELECT id, owner_id, sku, quantity, total_cents, status
FROM orders ORDER BY id DESC LIMIT 5;
SQL
```

留意整数金额、用户和幂等键的组合唯一约束、stock 非负检查以及 (owner_id, id DESC) 联合索引。数据库序列即使事务回滚也可能跳号，所以请用 count(*) 核对订单数。

## 社招常见追问

### 两个请求都看到最后一本书，为什么只能有一个成功？

如果业务代码都先读到 1，再各自把库存写成 0，就可能创建两张订单。这里把检查和扣减放在同一条 SQL 中。

```sql
UPDATE products SET stock = stock - $1
WHERE sku = $2 AND stock >= $1;
```

在本项目的读已提交事务中，先写的请求锁住商品行。后写的请求等待，然后检查新库存。第二次更新影响 0 行，返回库存不足，事务同时撤销刚插入的订单。运行 [TestConcurrentStock](../integration-test/orders_test.go)，32 个不同请求抢 10 件应得到 10 个 201、22 个 409，最终 10 张订单，库存 0。

### 服务器提交成功，但手机没收到响应怎么办？

手机需要用原键重试。数据库的 UNIQUE(owner_id, request_key) 让同一用户同一键只保留一条记录。插入冲突后，下一条 SQL 读取已提交订单，并比较商品和数量。若相同则返回原订单当前状态，若不同则 409。重新点一次购买要生成新键。这里没有在内存里用互斥锁，多个进程也能共享数据库约束。

### 确认和取消几乎同时到达，谁赢？

[Transition](../internal/repo/persistent/order/order.go) 对这张订单执行 SELECT FOR UPDATE，取得锁后调用 [实体规则](../internal/entity/order.go)。先提交的一方决定最终状态。另一方若试图切换终态会收到 409。重复同一个操作返回 200，只有第一次取消会回补库存。

| 当前状态 | 请求确认 | 请求取消 |
| --- | --- | --- |
| pending | confirmed，库存不变 | cancelled，库存加回购买数量 |
| confirmed | 原样返回 | 409 |
| cancelled | 409 | 原样返回 |

[TestCancelRollback](../integration-test/orders_test.go) 在临时表上增加约束，故意让库存回补失败。测试重新读取数据库，验证订单仍为 pending，库存仍为 9。移除约束再取消才能恢复到 10。

### 如何防止用户查看他人的订单？

从演示令牌获得用户标识，按用户和订单号一起查询。无权访问和订单不存在都返回 404。列表同样带用户条件。对比 TestIsolationRollbackAndPagination 中两个账号的请求，确认查询和写入都被限制。

### 一张表有很多订单，如何翻页？

按用户、订单号倒序查 limit + 1 行。若多出一行，把本页最后一条已展示记录的 id 作为 next_before。下一页从严格小于这个 id 的记录开始。它适合继续向后翻，不提供任意跳页或跨多次请求的一致快照。

## 动手改一次

1. 将一次购买上限从 100 改到 5。先给 [用例测试](../internal/usecase/order/order_test.go) 加入买 6 本的失败用例，再改业务规则、数据库约束和接口说明。已有库请追加版本迁移，并在 migrations.Apply 注册新版本。若旧订单超过上限，需要先考虑历史数据兼容性。
2. 增加一个“仅查看待确认订单”的筛选参数。分别为 Alice 和 Bob 创建订单，让 Alice 的某一单取消。验收时，筛选结果只显示 Alice 未取消、未确认的订单，翻到下一页也不会混入其他用户。
3. 为超时自动取消写出测试方案。先回答定时任务重复执行、用户恰好同时确认、库存回补失败三个场景。可复用现有状态迁移事务，避免另写一套回补逻辑。

修改后运行 `make check && make integration`。能独立说明哪条 SQL 决定是否扣库存、哪个约束防重复、哪次失败触发回滚，再用测试证实，就可以把这条链路作为面试讨论材料。并发正确性测试不提供线上 QPS 数据。
