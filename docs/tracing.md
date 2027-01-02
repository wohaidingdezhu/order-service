# 从一次慢下单追到 Agent 重复审批

先打开[请求追踪实验室](https://wohaidingdezhu.github.io/order-service/#traces)。点击「行锁下单」中的橙色条，再对照「首次批准」与「重复批准」。公开页面回放本机实验的四个独立请求，所有时间都来自实际采集。

## 先看懂一条时间线

一次 HTTP 请求从收到到响应的执行过程叫 Trace。每个有开始和结束时间的阶段叫 Span。时间条左端表示相对请求开始的时间，长度表示耗时。上一级阶段包含下一级阶段，不能把每行耗时相加。

| 所选请求 | 请求用时 | 阶段数 | 插入或更新次数 | 观察重点 |
| --- | ---: | ---: | ---: | --- |
| 建单 | 125.86 ms | 12 | 4 | 加锁查询用了 111.34 ms，占整笔约 88.5% |
| 第一次工具检查 | 1.11 ms | 14 | 1 | 服务端规则选择核对订单，只保存检查点 |
| 初次批准 | 3.68 ms | 16 | 5 | 复核任务和订单，取消、回补、写流水和事件、保存终态 |
| 同版本再次批准 | 2.91 ms | 4 | 0 | 命中已保存决定，只读取任务 |

这四条记录来自一次实验的不同 HTTP 请求，追踪编号各自独立。审批例子保留首个工具步骤和最终审批，中间两个步骤同样执行过。写操作次数是本次追踪中单条 INSERT 和 UPDATE 的数量，不代表受影响的行数。个别极短操作在导出后不足 1 微秒。

## 在本机复现

需要 Docker Compose、Go、Python 3 和可用的 18080、13000、19090、16686 端口。先停止占用同一端口的开发服务。请只在后台商店做实验。

```sh
make observe
make observe-check
make trace-check
```

第三条命令会锁住后台商店里咖啡杯的库存行，发起一笔模拟订单并等待 PostgreSQL 确认存在阻塞。脚本再持锁 80 毫秒，回滚故障事务，让下单继续。随后脚本创建 Agent 任务、推进三步，检查任务停在待审批阶段，只对刚刚创建的演示订单模拟买家批准，再重复批准一次。该脚本不会调用真实支付或模型。

检查终端打印的四个本机链接，或在 [Jaeger](http://127.0.0.1:16686) 选择 order-service。想手动操作时，在 web 目录运行 `npm ci` 和 `npm run dev`，打开[本机商店](http://127.0.0.1:5177/)。创建订单或推进任务后，点「在 Jaeger 查看最近一次写请求」。首次打开可能要等待批量导出。切换账号后入口清除，后台列表刷新不会覆盖最近一次写请求。

`bin/trace-samples.json` 是本机本轮结果。脚本只保留受限操作名、父节点位置、相对起点、耗时和慢操作标记。不要提交原始追踪响应、令牌或数据库记录。实验结束后停止前端，在项目根目录运行 `make observe-down`。订单与 Agent 步骤会保留，内存中的追踪记录会清空。Jaeger 仅限可信本机使用，匿名查询界面没有按买家划分访问权限。

## 顺着源码走

1. [应用装配](../internal/app/app.go) 在启用独立监控端口且设置 SHOP_JAEGER=1 时创建 OpenTelemetry SDK。日常 make dev 默认关闭。采集端通过容器内部网络使用 OTLP HTTP 向 jaeger:4318 发送数据，主机只绑定查询界面的回环地址。
2. [Gin 中间件](../internal/infrastructure/monitor/tracing.go) 只匹配普通 v2 订单列表与建单、Agent 列表与创建、任务命令路由。按模板创建根跨度，将带跨度的 Context 交给下一层。响应头 X-Trace-ID 与日志的 trace_id 关联。登录、未匹配路径与健康检查不采集。
3. [下单用例](../internal/usecase/checkout/checkout.go) 按建单名额和仓储操作拆分两个并列阶段。跟随者不重复进入仓储。子 Context 一路传到 pgx。
4. [pgx 钩子](../internal/infrastructure/monitor/timings.go) 复用 Prometheus 计时起点，按固定操作类别记录借连接、单语句和批次。[数据库跨度](../internal/telemetry/span.go) 对达到 50 ms 的语句或批次标记 db.slow。项目 SQL 使用大写 FOR UPDATE，匹配只做分类。它不分析执行计划，也不证明某次执行一定等锁。驱动耗时还包含网络与结果读取。这里另由 [Python 实验](../scripts/check-traces.py) 用 pg_blocking_pids 检查真实阻塞。
5. [Agent 用例](../internal/usecase/agent/service.go) 分别记录加载、规划、只读工具和检查点提交。模型输出先经过白名单，追踪只记服务端确定的工具名与规划来源。审批重试命中终态时记录 agent.replay。事务内还会复核版本，最终结果以数据库为准。
6. SDK 批量导出，队列上限 2,048 条跨度。过载时可以丢弃样本以避免阻塞下单。停服时用独立的 3 秒预算刷新队列。追踪只用于诊断，不能作为订单对账依据。

```go
// 用原始请求 Context 创建仓储子阶段。取消信号和截止时间仍然有效。
storeCtx, span := telemetry.Start(ctx, "checkout.repository")
defer span.End()
// 传递 storeCtx 才能让连接、查询和批次归入这个阶段。
order, created, err := s.Repository.Create(storeCtx, actor.ID, key, b)
```

## 练习与常见误区

- **慢在哪里**　对比获取连接和加锁查询耗时。连接获取很快时，先看数据库阻塞关系，再检查事务边界。单纯增加连接可能让更多事务同时等待。
- **谁决定工具**　点击工具选择。当前监控实验不启用 Qwen，来源是规则。真实模型验收另用 `make agent-test`。普通业务页面保留人工确认，模型无权批准。
- **重复批准**　比较批准与重放的写入数量。观察 [PostgreSQL 集成测试](../integration-test/tracing_test.go) 如何同时验证父子关系、敏感信息过滤、重放事件和库存对账。
- **中途终止**　打开 Agent 页，点击运行到审批，运行过程中点终止。刷新后任务应保持已终止，订单保持原状。阅读 [TestConcurrentAgentBusy](../integration-test/races_test.go)，解释为什么需要确认终止已提交才能取消模型请求。运行 `make integration` 或 `make stress` 复测。
