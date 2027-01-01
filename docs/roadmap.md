# Go + AI Agent + React 学习地图

## 现在从变量开始

打开 [34 集 Go 跟学](https://wohaidingdezhu.github.io/study-go/#/basics/go?at=p01)，沿用原来的分集顺序。学完变量再回到 [商店实验](https://wohaidingdezhu.github.io/order-service/#learn)，把购买数量从 2 改成 3，先猜库存，再拖动滑块。滑块只计算示例，不改真实库存。

在项目目录运行 `go run ./cmd/stock`，应看到剩余 8 件。把 [quantity](../cmd/stock/main.go) 改成 3，再运行应看到 7 件。接着试 11 件，验证库存是否仍然是 10。能解释为什么拒绝购买时库存不变，再进入下一集。

学习记录和个人笔记仍由原学习系统管理。这里不读取、不迁移个人笔记。每个后续知识点按同样的六项验收，先用一句话解释概念，再画可操作的调用图，给出中文注释代码、运行命令与预期结果、一个反例、业务源码与测试入口。

## 第一阶段 · P0 订单与工程基础

| 方向 | 当前能做的实验 | 接着补什么、如何验收 |
| --- | --- | --- |
| Go 与并发 | 先做 [Go 核心实训](go-core.md)，再对照 [下单测试](../integration-test/checkout_test.go) 和 [并发屏障](../integration-test/orders_test.go)，运行 make stress | 先学接口、Context、goroutine、channel、Mutex、WaitGroup，再研究 GMP、GC 和内存逃逸。给并发请求设置上限，验证取消后能退出 |
| Gin 和接口 | 从 [鉴权与错误码](../internal/controller/restapi/v1/router.go) 走到 [多商品入口](../internal/controller/restapi/v2/router.go)，对照两个版本 | 给 OpenAPI 契约补错误样例，用测试覆盖未知字段、无令牌、跨用户操作 |
| 数据库 | 运行 make integration 验证库存不足整单回滚、幂等、超时关闭和订单行锁 | 对比 PostgreSQL 和 MySQL 的 MVCC、隔离级别、死锁与索引策略。对百万行模拟数据记录执行计划、扫描行数、连接池排队时间。比较深页 OFFSET 与游标翻页 |
| Redis | 运行 [make cache-test](cache.md) 验证 Cache Aside、32 次并发冷读、慢查询和 Redis 故障时的下单与取消 | 增加按商品编号查询，验证空结果缓存、热点过期和多实例回源。分布式锁另做练习 |
| 消息 | 运行 [make mq-test](delivery.md) 验证 RabbitMQ 生产确认、消费 ACK、重投去重和死信 | 练习积压告警、人工重放与 Kafka 消费位点 |
| 权限 | 体验[三角色工作台](access.md)，验证权限、JWT 刷新与撤销 | 练 OAuth 2.0、跨实例会话、分店隔离和操作审计 |

## 同步推进 · 文具店 AI 助手

[订单助手](assistant.md)按固定规则选择只读工具，已接入本机 SSE、停止与重查、工具记录、身份隔离和断流测试。现在可以按上轮商品或主题追问，查阅八类商店资料，并用可选的本机 Qwen 练习结构化输出和候选选择。[知识库实验](retrieval.md)已接入文档切分、BM25、本机向量检索、引用溯源与 56 题回归评测。[Agent 任务](agent.md)已接入本机模型选工具、检查点、暂停恢复和人工审批。长期记忆和生成式回答仍在规划中。进入 [已有的五节助手课程](https://wohaidingdezhu.github.io/study-go/#/basics/advanced?at=shop-model) 继续本机练习。下面是后续两个项目的验收路线，表格不代表功能已上线。

| 项目 | 练习顺序 | 验收证据 |
| --- | --- | --- |
| 企业 AI 知识库助手 | Token、上下文窗口、Temperature、Prompt → 模型 API / SDK 和 Ollama 适配 → 结构化输出 → React 流式 SSE、中止、重试 | 保留两轮上下文，关闭页面后中止生成，记录首字延迟、总耗时、Token 消耗及成本 |
| 企业 AI 知识库助手 | 文档解析、切块、Embedding、pgvector → BM25 与向量混合检索、重排、引用溯源 → 短期记忆、长期记忆和压缩 | 用同一评测集记录命中率、答案正确率和无依据回答比例。无依据就明确说明，来源能定位到原文 |
| Agent 智能任务平台 | 决策、工具、观察、终止 → JSON Schema 校验和授权 → MCP Client / Server → 条件工作流和人工审批 | 先让工具只读。越权、外部文档中的指令和未审批的写操作都要被拒绝。保留每次工具输入、结果与 Trace |
| Agent 智能任务平台 | 持久化运行状态、断点恢复、取消和评测回归 → Go Eino 或 Python FastAPI、Pydantic、异步 SDK，按需比较 LangGraph / LangChain | 中断后能恢复到正确节点，已完成的副作用不重复，用户数据相互隔离 |

## 后续 · P1 与 P2

1. 先完成[持续压测、pprof 与 Grafana 练习](monitoring.md)，记录延迟分位数、积压和连接等待。运行 make go-bench 和 make go-trace，对照慢语句与调度等待。完成 [OpenTelemetry 与 Jaeger](tracing.md) 的单请求实验，再探索 RabbitMQ 跨进程追踪。
2. 在同一模块化单体上练限流、熔断、降级、超时和有界重试。通过故障实验理解分布式 ID、CAP、分布式事务和最终一致性。
3. 用 Linux、Nginx、HTTPS 和 Docker 配置环境，做一次数据备份与恢复。确有独立部署需求后再拆网关、服务发现、gRPC 和 Protobuf。Kubernetes、Helm 和自动扩缩容留到 P2。
4. 穿插基础练习。用一次 HTTP 请求解释 DNS、TCP、UDP、TLS 和连接复用；用数据库连接解释进程、线程、协程、内存、文件描述符与系统调用。用商品搜索、订单分页和待处理任务练数组、链表、哈希表、树、堆、队列、排序、二分、滑动窗口、递归和复杂度。每次通过 Git diff、代码审查、调试和重构复盘工厂、策略、适配器、观察者与依赖注入。
