# 订单助手 · 学习流式工具调用

先在[商店](https://wohaidingdezhu.github.io/order-service/)里用 Alice 买两只咖啡杯和一本手册，勾选满减券，提交后暂时不要付款。进入[订单助手](https://wohaidingdezhu.github.io/order-service/#assistant)，选择咖啡杯并点「查库存和待付款」。在全新演示环境中应看到库存 3 件、待支付 1 笔、合计 108.80 元。再切到 Bob，库存共享，待付款应为 0 笔。

- 点击「停止查询」，页面只保留已经收到的工具记录。重新查询会重新取数。
- 点击「替我付款」，只会出现权限提示，不会调用支付接口。回到我的订单可以核对状态。
- Pages 读取当前浏览器的演示数据，用短暂停顿展示处理顺序。本机版通过 Go 和 PostgreSQL 执行两个查询。工具由固定规则选择。问答中的本机模型参与商店资料筛选。另有独立的 [Agent 任务页](agent.md)，支持模型选择只读工具和买家审批。

## 先看一条事件，再看整个调用过程

SSE 是服务器在同一个 HTTP 响应里持续发送事件的方式。这里用 fetch 发起 POST，读取响应流，事件内容是 JSON。一条消息以空行结束。浏览器收到网络分块时，一个汉字可能还没有传完，也有可能同时收到几条事件。

| 顺序 | 文件和职责 | 输入和输出 |
| --- | --- | --- |
| 1 | [React 组件](../web/src/Assistant.tsx)选择任务并创建 AbortController | 查库存和待付款 → overview 与商品 SKU |
| 2 | [本地代理](../web/serve.mjs)使用对应演示身份的 JWT，边读边转发 | 浏览器中断时也取消向 Go 的请求 |
| 3 | [Gin 控制器](../internal/controller/restapi/v2/assistant.go)检查登录身份、JSON 和大小，再开启事件流 | 缺少令牌返回 401，员工身份返回 403，未知字段返回 400 |
| 4 | [只读工具](../internal/usecase/assistant/run.go)按任务分派，每步检查 Context | getStock 读取商品列表，pendingSummary 从当前买家会话取 ID |
| 5 | [订单仓储](../internal/repo/persistent/checkout/checkout.go)只聚合未过期的待支付订单 | count 和以分计的 sum，不加载个人订单明细 |
| 6 | [流解析器](../web/src/assistant.mjs)增量解码，在空行处分帧 | tool → result → tool → result → done。拒绝用 denied，流内错误用 error |

商品列表可能命中 Redis。库存与待付金额在不同时间读取，不保证属于同一事务快照。助手只展示结果，最终库存以下单事务为准。

## 本地复现

第一个终端在项目根目录执行 `make dev-cache`，第二个终端执行 `cd web && npm ci && npm run dev`。打开[本机订单助手](http://127.0.0.1:5177/#assistant)，或从第三个终端读取本机代理。仅限本机教学，不要公开代理端口。

```bash
curl -N http://127.0.0.1:5177/v2/assistant/stream \
  -H 'X-Shop-User: alice' -H 'Content-Type: application/json' \
  -d '{"intent":"overview","sku":"GO-MUG"}'
```

stock、overview 要求提供 sku，pending、pay 不携带商品编号。这四种 intent 均不接受非空的 question 或 topic。尝试额外传入 owner，预期 HTTP 400。将 intent 改成 pay 并去掉 sku，只收到一条 denied。真实接口由 JWT 确定账号，不能从工具参数切换买家。

```bash
go test -race -v ./internal/usecase/assistant
make integration-all
cd web
npm test
npm run build
npm run smoke
```

常见错误是把断开连接视为正常结束。只有收到明确的终止事件，客户端才能确认结果完整。测试覆盖中文逐字节拆分、多帧合并、突然断流、取消后跳过第二次查询，以及跨账号隔离。取消会停止等待，不能撤回已经完成的查询。真实查询通常很快，想练习手动停止可用 Pages 演示。

## 从提问到引用 · 观察一次追问

1. 在助手中输入「退款后积分怎么算？」。展开工具记录查看 searchGuide，点击「依据」可阅读对应文档。再问「举个例子」，应看到实付 108.80 元时增加 108 分，整单退款后净积分为 0。
2. 输入「咖啡杯还有几只？」再问「那键盘呢？」和「它还有多少库存？」。对照工具参数，最后两次都应查 KEYS。页面保留最近六轮，只用最近成功的一轮解析追问。切换买家、离开页面或清空对话后，再问「它还有多少库存？」应提示指定商品。
3. 输入「可以开电子发票吗？」。资料里没有这个主题，应提示找不到依据。关键词匹配可能漏掉同义词，也可能命中无关资料，遇到含糊问题应核对引用。

[前端解析](../web/src/guide.mjs)先把文本转换成工具参数。资料查询使用下面的请求。把请求体改成 `{"intent":"guide","topic":"points"}` 就能单独复现追问。question 与 topic 二选一，问题最多 120 个字符，主题必须已登记。两者同时填写或附带商品编号会返回 400。

```bash
curl -N http://127.0.0.1:5177/v2/assistant/stream \
  -H 'X-Shop-User: alice' -H 'Content-Type: application/json' \
  -d '{"intent":"guide","question":"退款后积分怎么算？"}'
```

[Go 检索](../internal/usecase/assistant/guide.go)与浏览器共用[八类资料](../internal/usecase/assistant/topics.json)。每命中一个词加一分，同分保留文件顺序。Go 最多取前三条，先把第一条的答案和主题通过 SSE 发回。前端用主题查找文档链接。追问示例直接按主题读取，服务端无需保存聊天记录。

关键词未命中时进入[文档与语义检索实验](retrieval.md)。页面可展开原文，文档链接直接定位到对应标题。下方候选选择与向量实验可以分别启动。

## 本机模型实验 · 选择补充资料

在根目录用 `make dev-ai` 代替 `make dev-cache` 启动后端，另一个终端照常启动前端。首次需要联网下载 Ollama 镜像和 [Qwen2.5 0.5B](https://ollama.com/library/qwen2.5:0.5b) 权重。模型服务仅绑定本机 11459 端口。Pages 不连接模型。

- 命中两到三条资料时，[适配器](../internal/infrastructure/ollama/rank.go)将当前问题原文和候选标题交给模型，使用 [Ollama 结构化输出](https://docs.ollama.com/capabilities/structured-outputs)限制返回的标题。程序不会附加账号、令牌、订单记录或历史对话。问题原文可能包含你主动填写的信息，请使用演示数据。
- Go 再次核对返回值。选择相同就标记一致，选择不同就追加对应资料。模型不能改写主答案、构造链接或触发交易。运行 `docker compose stop model` 再问退款积分，应该先看到积分答案，再看到「关键词回退」和「查询完成」。用 `make model-up` 恢复。
- `make model-test` 用四组指定的候选标题单独测模型，记录每题耗时和命中数。一次实测命中 3/4，模型将退款积分问题归到了退款流程。这是保留主答案的原因。测试通过表示调用成功且选项合法，四个样例不能代表整体准确率。
- [共享评测集](../internal/usecase/assistant/eval.json)另有 20 题，用于验证 Go 与浏览器的关键词首选和无依据处理。新增主题时，先加一个应命中的问题和一个容易混淆的反例，再运行上面的前后端测试。CI 不下载模型。完成实验后停止两个终端并执行 `make compose-down`，数据库和模型卷会保留。

## 数据库实验 · 同一条 SQL 为什么选择不同索引

启动数据库后，在项目根目录执行以下命令。脚本只在事务内创建和操作临时表，最后回滚。

```bash
docker compose exec -T db psql -X -U orders -d orders -v ON_ERROR_STOP=1 < docs/pending-plan.sql
```

[查询计划实验](pending-plan.sql)生成 10 万行，比较相同查询在增加候选索引前后的计划。第一组有两个买家，Alice 应有 200 笔、共 2176000 分。第二组有 1000 个买家，user-7 应有 10 笔、共 108800 分。先检查结果，再看实际扫描行数和 Buffers，最后才看执行时间。

候选索引只包含 pending 行，先按账号等值查找，再按到期时间筛选。双账号样例里数据库可能沿用已有的到期时间索引。账号数量变多时，组合索引可以更早缩小范围。INCLUDE 提供金额列，能否免去回表还取决于可见性。每个索引都有维护成本，本项目暂只在实验中创建这个候选索引。不同环境、统计信息和数据分布都可能改变执行计划。
