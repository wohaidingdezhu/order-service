# 从一笔慢订单学会看监控

打开[订单性能诊断](https://wohaidingdezhu.github.io/order-service/#diagnostics)。先比较正常下单和行锁干扰，再展开 3 轮明细。下半页可以模拟 Redis 故障、限频与恢复。这些数据来自本机实验，公开页面不读取任何人的监控服务。

## 先看一次真实请求

1. 在项目根目录运行 `make observe`。需要 Go、Docker Compose 和可用的 18080、13000、19090 端口。若已启动本机订单 API，先停止那个进程。初次运行会拉取镜像并编译 Linux 版 API。
2. 运行 `make observe-check`，使用 Python 3 检查采集、告警规则、数据源和 10 个面板的查询。打开 [Grafana](http://127.0.0.1:13000/d/shiwu-orders) 和 [Prometheus](http://127.0.0.1:19090/alerts)。
3. 另开终端，进入 web 目录，首次运行 `npm ci`，随后执行 `npm run dev`。在[本机秒杀页](http://127.0.0.1:5177/#flash)提交一笔申请，去「我的订单」取消它。回到 Grafana 看 HTTP 202 和普通订单操作。若没有新流量，速率曲线可能为空。一次操作在相邻采样之间完成时，瞬时队列也可能一直显示 0。
4. 停止前端后执行 `make observe-down`。监控实验使用独立的临时数据库和消息队列，停止后实验数据会丢失，日常开发订单库独立保留。

这个 Compose 环境只用于本机练习。主机通过回环地址访问 API、Grafana 和 Prometheus，Grafana 开启匿名只读。指标端口只供容器网络访问。日常开发服务默认不开启采集。需要单独调试时可用 `METRICS_ADDR=127.0.0.1:19091 make dev-flash` 后访问 [独立指标端口](http://127.0.0.1:19091/metrics)。不要将实验端口或 Grafana 匿名访问暴露到公网。

## 如何从指标定位等待发生在哪里

| 观察顺序 | 指标与概念 | 下一步 |
| --- | --- | --- |
| 先看采集是否正常 | up 表示 Prometheus 能否访问采集端。shiwu_flash_sample_ok 表示数据库采样成功 | 样本失效时保留上次有效值并标记无效，面板隐藏这些旧数据。先查采集，避免把断线误当成积压清零 |
| 请求是否变慢 | shiwu_http_requests_total 是累计响应数，按状态码分组。shiwu_http_duration_seconds 是耗时直方图 | 区分库存不足 409、限频 429、快速拒绝 503。失败响应很快时，P95 可能降低 |
| 等名额还是等连接 | shiwu_checkout_waiting 是 Go 中的建单队列长度，shiwu_checkout_active 是已放行数量。shiwu_db_acquired 和 shiwu_db_limit 表示连接占用和上限 | 排队上升但仍有空连接时，检查热点商品和行锁。空池等待总时长增长时，再查长事务和连接争用 |
| 消息卡在哪里 | shiwu_flash_queued 统计尚未处理的申请，shiwu_flash_unsettled 统计已写终态但未完成结算的申请 | 前者先查 RabbitMQ 和消费者，后者先查 Redis。两项读取 PostgreSQL 申请表，均不能直接代替 RabbitMQ 队列深度 |
| 是否在保护 Redis | shiwu_flash_breaker_open 为 1 表示限制新申请，shiwu_flash_short_circuits_total 记录实际跳过 Redis 的请求 | 结合 503 数量判断。熔断期间仍能查询历史申请，终态补偿走独立路径 |

[启动层](../internal/app/app.go)把[监控中间件](../internal/infrastructure/monitor/metrics.go)注入 Gin。请求完成时按路由模板记录状态码和耗时，未知路径统一为 unmatched，不使用 URL 查询、买家、令牌或订单号做标签。每 3 秒在后台读取未结算记录，单次预算 500 毫秒。Prometheus 每 3 秒抓取一次快照，抓取本身不向数据库发送 SQL。

### 一条查询看懂 P95

```promql
histogram_quantile(0.95,
  sum by (le) (
    rate(shiwu_http_duration_seconds_bucket{method="POST",route="/v2/orders"}[1m])
  )
)
```

每个桶记录落在某个耗时上限以内的累计次数。rate 先计算一分钟里的增长速率，sum 保留桶上限 le，最后在桶内估计第 95 百分位，单位为秒。SQL 等待时 CPU 可能很闲。结合行锁实验与连接等待，再决定是否优化 Go 代码。

## 持续压测和 CPU 样本

这些命令在开发 PostgreSQL 中创建独立测试 schema。压测器使用环回 HTTP 服务，不接受外部目标。它与上面的 Grafana 临时环境分别运行，压测结果写入本地 bin 目录，不会出现在该看板里。

```sh
make soak                  # 默认每阶段 8 秒，生成 bin/soak.json
make profile SOAK_SECONDS=3
go tool pprof -http=127.0.0.1:16060 bin/soak.test bin/soak.cpu
make compare               # 每阶段 5 秒，两个版本交替执行 3 轮
make compose-down
```

[持续测试](../integration-test/soak_test.go)使用 12 个并发执行者，每个执行者完成一次买杯、取消后才发下一笔。只用两位演示买家的令牌，所有购买意图使用不同编号。阶段时长可设为 2 到 60 秒，结束后等待最后一笔取消。对账要求所有订单已取消，库存恢复为 50，每笔订单对应两条库存流水和两个订单事件。失败时测试直接报错。

- 正常阶段没有额外的干扰事务。
- 行锁阶段由测试事务锁住同一商品约 65 毫秒，释放后等 95 毫秒再做一次。
- 解除干扰阶段撤掉测试事务，继续以相同并发下单。

每秒响应数同时计入建单和取消，P95、P99 只计建单。原始耗时排序后取最近秩，连接和排队数每 10 毫秒采样。CPU 样本包含同一进程的客户端、Gin 和 Go 数据库驱动，数据库进程的 CPU 消耗不在其中。采集样本会引入开销，所以展示数据来自未开 CPU 采样的对照实验。pprof 只读取本地文件，业务 API 不注册调试接口。

### 为什么继续逐条发送 SQL

[对照脚本](../scripts/compare-checkout.py)使用 Git、Python 3 和 Go overlay 在临时目录应用[批量发送补丁](../deployments/monitor/experiment/batch.patch)。实验版本将库存修改、流水和事件合并成一次批量发送，仍检查受影响行数。常规构建不包含该补丁。运行结果写入 bin/comparison.json。

| 每阶段 5 秒，3 轮中位数 | 逐条 P95 | 批量 P95 | 逐条响应数/秒 | 批量响应数/秒 |
| --- | ---: | ---: | ---: | ---: |
| 正常下单 | 44.90 ms | 39.77 ms | 518.03 | 620.39 |
| 行锁干扰 | 112.45 ms | 166.22 ms | 306.23 | 254.12 |
| 解除干扰 | 45.55 ms | 128.11 ms | 511.08 | 390.29 |

[18 组原始记录](../web/src/soak.json)合计 19,662 笔下单与取消。批量版本在行锁阶段 3 次 P95 分别是 190.52、166.22 和 97.97 毫秒，波动很大。另用每阶段 2 秒复查脚本，行锁阶段批量版本中位数为 97.54 毫秒，逐条为 112.56 毫秒。结论对时长和环境敏感，暂时保留逐条实现。不能据此推算生产容量或认定批量必然更慢。

## 熔断、探测与告警

[熔断器](../internal/infrastructure/flash/breaker.go)只保护单进程的 Redis 活动预占。连续 3 次依赖错误后，接下来 3 秒直接返回 503。冷却到期由下一次请求探测，成功后重新放行，失败再冷却 3 秒。限频和满额说明 Redis 有响应，主动取消不计故障。旧请求通过轮次编号隔离，避免迟到成功提前打开通道。

```go
// 冷却中，或者已有一个请求在探测时，直接拒绝后续请求。
if b.probing || time.Now().Before(b.next) {
    b.rejected++
    b.mu.Unlock()
    return entity.ErrFlashUnavailable
}
```

[告警规则](../deployments/monitor/rules.yaml)覆盖监控端口不可达、数据库采样失败、建单排队和秒杀结算超时。规则只在 Prometheus 内显示，没有配置外部通知。监控实验实测中，关闭 Redis 后按顺序提交 7 次申请，前三次访问失败，后四次快速拒绝。恢复 Redis，停止 RabbitMQ 再提交申请，HTTP 返回 202，积压从 0 到 1。最老申请超过 30 秒且持续 6 秒后 FlashDelayed 触发。恢复队列后消费者自动建单，积压归零，告警解除。

**练习**　在网页上连续模拟 3 次故障，再点正常申请，解释为什么 Redis 调用数没有增长。跳过冷却后模拟限频，观察失败计数清零。最后回看压测表，试着解释为什么有空闲连接时买同一只杯子仍然可能很慢。
