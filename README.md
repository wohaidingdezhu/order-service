# 拾物商店 · React + TypeScript + Go 订单服务

[打开商店](https://wohaidingdezhu.github.io/order-service/) · [学习地图](https://wohaidingdezhu.github.io/order-service/#learn) · [多商品源码导读](docs/checkout.md) · [技术路线](docs/roadmap.md)

**本机后台商店**　在仓库根目录运行 `make shop`，打开[本机 Agent](http://127.0.0.1:5177/#agent)。前端、Go、Qwen 和监控由 Docker Compose 管理，关闭终端后仍可使用。运行 `make shop-status` 检查前端资源、接口、数据库和模型。首次启动需要 Go、Node.js、Python 3.9+、Docker Compose 和网络。订单和 Agent 检查点保存在独立 PostgreSQL 数据卷，重建容器后仍可恢复。[持久化、备份与恢复演练](docs/persistence.md)。[启动、恢复和停止说明](docs/agent.md#后台运行与自检)。

**在线体验**　把 2 只咖啡杯和 1 本 Go 实战手册加入购物车，勾选满减券，合计 108.80 元。在“我的订单”模拟支付，转到[商户工作台](https://wohaidingdezhu.github.io/order-service/#merchant)发货。回到买家确认收货和申请退货，再由[客服工作台](https://wohaidingdezhu.github.io/order-service/#support)模拟退款。点击头像可切换演示身份。GitHub Pages 只运行前端，数据按浏览器保存，不上传订单。

**Go 核心实训**　从[切片与拷贝](https://wohaidingdezhu.github.io/order-service/#go-core?topic=slice)复盘一次并发下单竞态。12 题涵盖值与引用、接口、并发、GMP、GC 和逃逸，配套[中文源码导读与验收练习](docs/go-core.md)。在本机执行 `make go-lab`，不依赖数据库。

**请求追踪实验室**　在[交互时间轴](https://wohaidingdezhu.github.io/order-service/#traces)查看真实行锁等待、Agent 只读工具、首次审批与重复审批。运行 `make observe` 后用 `make trace-check` 在后台商店复现。自动推进时支持终止，终止事务提交后会取消同实例正在规划的请求。[OpenTelemetry 与 Jaeger 中文实训](docs/tracing.md)。

**订单性能诊断**　在[交互页面](https://wohaidingdezhu.github.io/order-service/#diagnostics)切换 P50、P95、P99，查看同一笔建单的准入和仓储耗时。体验 512 人排队时如何减少多余检查，模拟 Redis 熔断与恢复。用 `make observe` 启动独立 Prometheus 和 Grafana 实验，用 `make compare` 复核三轮数据。[监控、持续压测与排障教程](docs/monitoring.md)。

**咖啡杯秒杀**　在[活动页面](https://wohaidingdezhu.github.io/order-service/#flash)申请名额、刷新、消费消息、重复投递，再到我的订单核对库存与订单。使用 `make dev-flash` 连接真实 Redis、PostgreSQL 和 RabbitMQ。[中文调用链与故障练习](docs/flash.md)。

**高并发实验室**　打开[热点隔离](https://wohaidingdezhu.github.io/order-service/#concurrency?case=pool)，观察 600 人抢杯子时能否单独买书。阅读[连接池排队与背压](docs/isolation.md)。在[交互页面](https://wohaidingdezhu.github.io/order-service/#concurrency)推演抢购、重复下单、Agent 推进与并发审批，对照 128 和 512 并发的[实测数据与练习](docs/concurrency.md)。

**真实模型实训**　在[Agent 任务页](https://wohaidingdezhu.github.io/order-service/#agent)展开「查看 Qwen 实测回放」，逐步核对候选工具、耗时和 Token。运行 `make observe-ai` 启动独立后台商店，前端连接本机 Go 后即可观察实时调用。[实训与数据口径](docs/agent.md#如何确认这一步调用了模型)。

**Agent 任务**　在[任务页](https://wohaidingdezhu.github.io/order-service/#agent)创建演示订单，勾选「模拟下次响应丢失」，观察页面找回检查点并暂停，手动继续后由买家决定是否批准。Pages 模拟流程。本机运行 `make dev-ai` 启用 Qwen 选择只读工具和 PostgreSQL 检查点，`make agent-test` 验证真实模型与审批。[中文实践与源码导读](docs/agent.md)。

**知识库实验**　在[助手页面](https://wohaidingdezhu.github.io/order-service/#assistant)问「商品列表为什么显示旧数量？」，展开原文、匹配词和分数。Pages 支持离线 BM25。本机运行 `make dev-guide` 体验 pgvector 语义检索，运行 `make guide-test` 对比三种检索方式。[阅读调用链、故障实验与 56 题评测](docs/retrieval.md)。

**订单助手**　在[助手页面](https://wohaidingdezhu.github.io/order-service/#assistant)查库存和待支付金额，可以停止、重查或测试支付拒绝。试着问「退款后积分怎么算？」再追问「举个例子」，点击依据查看对应文档。页面保留最近六轮对话，切换账号即清空。Pages 使用浏览器模拟与离线资料。本机用 Go SSE 执行只读查询，可用 `make dev-ai` 启动本机 Qwen 协助选择补充资料，运行 `make model-test` 查看命中数和耗时。[调用链与 10 万行查询计划实验](docs/assistant.md)包含中文代码导读、运行命令和预期结果。

**角色与会话**　[权限实验和 JWT 调用链](docs/access.md)覆盖买家隔离、商户发货和客服退款。直接调用 v2 接口时需先换取会话，v1 保留原有教学凭证。

**本地联调**　建议使用 Node 24、Go 1.27 和 Docker Compose。在项目根目录运行 `make dev`，另开终端从项目根目录启动前端。

```bash
cd web
npm ci
npm run dev
```

打开 http://127.0.0.1:5177/ 。本地版的购物车保存在浏览器，订单经本机代理交给 Gin 和 PostgreSQL。代理只适用于本地教学，不能公开部署。前端修改后重启 npm run dev 重新构建。在 web 下执行 npm test 和 npm run build 可检查演示逻辑、TypeScript 与 Pages 构建。安装 Chrome 后运行 `npm run smoke` 检查手机和桌面业务流程，也可用 CHROME_PATH 指定 Chromium 可执行文件。主分支的 [Pages 发布](.github/workflows/pages.yml) 等待前端浏览器测试、Go 检查和联合测试全部成功。

**商品缓存**　需要 Redis 时用 `make dev-cache` 启动 API。进入本机学习地图，点“读取本机接口”观察库存来源。[缓存实验](docs/cache.md) 演示并发查询、停机回退和慢查询写回。

**消息队列**　在第三个终端执行 `make worker`，刷新“我的订单”并展开订单记录，检查收货积分和退款扣回。[投递与重复消费实验](docs/delivery.md) 包含真实队列测试和故障排查。Pages 只模拟事件，未连接本地数据库和队列。

## 单商品入门练习

从一次“买两本书”开始，跟踪 HTTP 请求怎样变成一行订单，再看看网络重试、并发抢购、取消失败分别会发生什么。适合在 GoLand 中打开本目录，单步阅读或修改。

实现使用 Go 1.26+、Gin、pgx 和 PostgreSQL 16。分层和状态迁移参考 [evrone/go-clean-template](https://github.com/evrone/go-clean-template/tree/81cdf971b2df385b15106b5237c68359bae1f481)，保留了上游 [MIT 许可](LICENSE)。这里使用 [Gin](https://github.com/gin-gonic/gin) 提供 REST 接口，独立实现订单业务。本地学习环境另有一份原版仓库，放在 `../_reference/go-clean-template`，运行时无需依赖它。

## 第一次跑

准备 Go 1.26 或更高版本、Make、OpenSSL 和带 Compose v2 的 Docker。先启动 Docker 引擎。如果这台 Mac 使用 Colima，可以执行 `colima start`。

**终端一**进入本目录，启动服务。

```bash
cd order-service
make dev
```

看到“订单服务启动”后保持窗口打开。首次启动会生成本地 `.env` 和 `.env.staff`、启动独立的 PostgreSQL、建表并插入八种商品。再次启动会保留已有订单和库存。API 默认监听 `127.0.0.1:18080`，数据库只绑定本机 `15439` 端口。

**终端二**执行客户端演示。

```bash
cd order-service
make demo
```

| 依次看到的响应 | 应该观察什么 |
| --- | --- |
| GET 商品列表，200 | 在初始库中，GO-BOOK 的 stock 为 10 |
| 第一次 POST 下单，201 | 买 2 本，单价 5900 分，合计 11800 分 |
| 重试 POST，200 | id 和上一次相同，只存在一张订单 |
| GET 商品列表，200 | 库存为 8，重试没有再扣 2 本 |
| POST 取消，200 | status 变成 cancelled |
| 再次 GET 商品列表，200 | 库存恢复到 10 |

每次演示使用新的幂等键，并留下一条已取消的订单。订单号由数据库生成，允许跳号。若你已手动下单，按演示前的库存计算变化。

在终端一按 Ctrl+C 停止 API，随后执行 `make compose-down` 停止数据库并保留数据卷。下次执行 `make dev` 继续。

## 自己发一次请求

请求是客户端发给服务器的指令，响应是服务器返回的状态码和数据，数据库负责保存服务重启后仍需保留的记录。下列命令在终端二执行。令牌由脚本在本机随机生成，不要分享 .env。

```bash
source .env
base="http://$HTTP_ADDR/v1"
key=$(openssl rand -hex 12)
curl -i "$base/orders" \
  -H "Authorization: Bearer $ALICE_TOKEN" \
  -H "Idempotency-Key: $key" \
  -H 'Content-Type: application/json' \
  -d '{"sku":"GO-BOOK","quantity":2}'
```

只重复上面的 curl 命令，观察 201 变成 200。保留同一个 key，把 quantity 改为 3，预期返回 409 和 key_conflict。要再次购买，重新生成 key。将响应里的订单号赋给 id，执行下面的查询和取消。

```bash
id=1  # 换成刚才响应的 id
curl -i -H "Authorization: Bearer $BOB_TOKEN" "$base/orders/$id"
curl -i -H "Authorization: Bearer $ALICE_TOKEN" "$base/orders/$id"
curl -i -X POST -H "Authorization: Bearer $ALICE_TOKEN" "$base/orders/$id/cancel"
```

Bob 应看到 404，Alice 能查到自己的订单。打开 [源码导读与社招练习](docs/guide.md) 查看断点、SQL 和并发测试。

## 接口约定

/v1 下的接口都需要 Authorization 请求头，值为 Bearer 加空格和令牌。请求体使用 application/json，最大 4096 字节。错误响应包含 code、message、request_id。按响应头 X-Request-ID 可在终端一找到对应的结构化日志。

| 方法与路径 | 规则 |
| --- | --- |
| GET /livez | 进程存活 |
| GET /readyz | 数据库及表可读返回 200，暂不可用返回 503 |
| GET /v1/products | 商品列表，金额单位为分 |
| POST /v1/orders | 请求体只含 sku 和 quantity，数量 1 至 100。必须有 Idempotency-Key |
| GET /v1/orders?limit=10&before=0 | 本人订单按 id 倒序，limit 为 1 至 50。用返回的 next_before 作为下一页 before，字段缺失即结束 |
| GET /v1/orders/:id | 只允许查看本人订单 |
| POST /v1/orders/:id/confirm | 确认预订，进入 confirmed，无需请求体 |
| POST /v1/orders/:id/cancel | 取消预订，进入 cancelled，回补库存，无需请求体 |

幂等键是客户端给一次购买意图取的唯一编号，接受 1 至 64 位字母、数字、点、下划线或短横线。不同用户的键相互独立。网络超时后复用原键和原请求体，服务返回同一订单的当前状态。已提交的订单会一直占用这个键。库存不足会回滚，后续重试仍可能成功。

## 验证与维护

| 命令 | 用途 |
| --- | --- |
| make format | 格式化 Go 源码 |
| make check | go vet、单元测试与竞态检测、编译、格式检查。未设置 TEST_DATABASE_URL 时跳过数据库用例 |
| make shop-backup / shop-verify | 导出本机数据库并在隔离库验证恢复 |
| make shop-vault-init / shop-vault-backup / shop-vault-list / shop-vault-fetch | [加密快照与 S3 恢复演练](docs/persistence.md#加密快照与异地备份)，默认仅在本机执行 |
| make shop-restart-test | 在专属测试卷中两次替换 PostgreSQL 容器，验证订单和审批断点 |
| make integration | 启动本机独立数据库并执行真实 PostgreSQL 集成测试，生成 coverage.out |
| make integration-all | 联合运行 PostgreSQL、Redis 和 RabbitMQ 集成测试，统计 internal 和 migrations 的语句覆盖率 |
| make cache-test | 真实 Redis 回源、慢读竞态、库存失效与故障回退测试 |
| make dev-flash | 启动限量活动 API、缓存与活动消息消费者 |
| make flash-test | 验证跨实例预占、异步建单、重投与补偿 |
| make observe / observe-check / observe-down | 启动、检查、停止监控环境，保留后台商店数据卷 |
| make go-lab / go-bench / go-trace | 运行 12 个 Go 示例、并发回归、内存基准与调度追踪 |
| make queue-bench | 对比 1、64、512 人同商品队列的放行开销 |
| make soak / profile / compare | 持续压测、采样 CPU、对比两种 SQL 发送方式 |
| make isolation-test | 用 128 人抢购和 600 请求过载两组场景验证连接池隔离与重试 |
| make load-test | 运行 5 轮并发实验，默认 128 个请求，可用 WAVE_SIZE=512 调整 |
| make stress | 将并发一致性测试各重复 10 轮 |
| make mq-test | 真实 RabbitMQ 重投、消费去重和死信测试 |
| make migrate-up | 对本项目的本地数据库应用迁移，不插入样例商品 |
| make build | 编译为 bin/order-service 和 bin/order-worker |

集成测试每次新建随机 schema，结束自动清理。测试通过 Gin 的 HTTP 入口访问真实数据库。`make demo` 会额外验证本地 TCP 监听和客户端。CI 配置见 [.github/workflows/ci.yml](.github/workflows/ci.yml)。

## 排错

- **无法连接 Docker**。先运行 `docker info`，确认 Docker 引擎已启动。仅执行 `make check` 无需数据库。
- **端口已占用**。修改 .env 中的 HTTP_ADDR 或 DB_PORT，重新执行 `make dev`。已有服务正在运行时，直接在另一个终端执行 `make demo`。
- **连库失败**。检查 `docker compose ps` 和 `docker compose logs --tail=30 db`。已有数据卷保留首次初始化的密码，需使用原 .env，避免覆盖。
- **401**。重新在当前终端执行 `source .env`，检查令牌和空格。GoLand 直接运行 main 不会自动读取 .env，初次学习建议用内置 Terminal 执行 make dev。
- **409 out_of_stock**。查询自己的 pending 订单并取消不需要的预订。重启不会补货。

## 适用范围

上文提到的 confirm 是 /v1 的单商品预订确认。/v1 待确认订单持续占用库存。商店使用 /v2 多商品订单，支持 15 分钟超时释放、模拟支付和整单售后。公网部署前应接入正式身份服务、令牌轮换、访问限流、TLS、正式支付与商户权限、监控告警和备份恢复。吞吐量和延迟需在目标环境单独压测。
