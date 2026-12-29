# 订单助手如何找到原文

先打开[订单助手](https://wohaidingdezhu.github.io/order-service/#assistant)，点「商品列表为什么显示旧数量？」。展开「核对原文与检索分数」，找到前两名的匹配词。试着解释为什么「数量」也出现在退款资料里，而「旧数」会帮助找到缓存文档。

再输入「支持货到付款吗」。本项目没有发布这项规则。展开「为什么没有匹配？」，比较两次检索的第一名和领先分数。没有依据时，助手应说明资料不足。没有匹配到资料并不表示商店一定不支持这项业务。

## 看一条请求经过哪些层

| 顺序 | 代码 | 何时执行，传递什么 |
| --- | --- | --- |
| 1 | [React 与工具选择](../web/src/guide.mjs) | 发送前把问题转换成受限的 intent。查商品或待付款调用原有工具，规则问题交给 guide |
| 2 | [Gin 入口](../internal/controller/restapi/v2/assistant.go) | 本机校验买家身份与参数，再打开 SSE。上轮主题只读取已登记的示例 |
| 3 | [关键词](../internal/usecase/assistant/guide.go) | SAVE10 等明确词直接选主题，避免每次查询都等待模型。登录过期优先归入会话 |
| 4 | [Go 文档检索](../internal/usecase/assistant/search.go) | 没有关键词时对公开段落计算 BM25。本机启用向量开关时再调用 Search |
| 5 | [Ollama](../internal/infrastructure/ollama/embed.go) 与 [pgvector](../internal/infrastructure/knowledge/store.go) | 当前问题转换为 1024 维向量，参数化查询本版本的前两名。返回首选主题、相似度和领先幅度 |
| 6 | [合并与呈现](../web/src/Assistant.tsx) | Go 在 result 事件中返回主题、规则答案和评分说明。页面按已登记的主题显示原文和链接，用相同资料计算分数条 |

Pages 只执行浏览器里的[关键词和 BM25](../web/src/search.mjs)，不会发起向量请求。本机语义检索只把当前问题原文发给本机模型，不附加历史对话、凭证或交易记录。请使用演示数据，不要输入个人资料。答案取自维护过的主题库，模型只参与检索。这里练习的是 RAG 中的检索、拒答与溯源，还没有自由生成回答。

## 三种分数如何理解

- **关键词**按包含的登记词数排序。同分时保留资料顺序。短词有歧义，例如「过期」既可能指支付，也可能指登录。
- **BM25** 衡量词的匹配程度。中文按相邻两个字切分，英文和数字按完整词处理。一个词出现在越多段落里，区分度就越低。重复词的贡献逐渐变小，较长段落也会做长度修正。本项目取 k1 = 1.2、b = 0.75。第一名至少 3.5 分且领先至少 1 分才采纳。
- **向量**用 1 减去余弦距离计算相似度。第一名至少 0.54 且领先至少 0.04 才采纳。只有八段资料，直接精确比较即可。两路均通过门槛时必须选中相同主题，有冲突就拒答。只有一路通过时使用这一路。

这些阈值来自当前小样本，分数不能当作正确率。新增主题或更换模型后应重新评测。分数展示会四舍五入，判断使用原值。若向量库不可用或超过 4 秒，保留 BM25 的判断。用户主动停止时结束整个请求。

## 本机实验

需要 Docker、Go 和 Node.js 24。先停止其他占用本项目端口的开发进程。在项目根目录运行以下命令。

```bash
# 终端一，首次下载向量库镜像和模型权重，创建专用索引后启动 API
make dev-guide
```

```bash
# 终端二
cd web
npm ci
npm run dev
```

打开[本机助手](http://127.0.0.1:5177/#assistant)。问「买满一百能少付十块吗」。这句话不含 SAVE10 或优惠券等登记词。实测 BM25 得 0 分，向量相似度约 0.715，命中满减券。追问「举个例子」，应看到 108.80 元的结算过程。

```bash
# 终端三，在根目录复现评测与故障
make guide-test
docker compose stop knowledge
# 此时问「商品列表为什么显示旧数量？」并展开分数，应看到回退说明
make guide-up
# 结束后先停止两个开发终端，再关闭服务，保留数据库和模型卷
make compose-down
```

向量库独立绑定 127.0.0.1 的 15449 端口。Ollama 监听本机 11459 端口。索引表仅保存版本、主题、公开段落和向量。普通开发和 CI 无需下载模型。`make dev-ai` 仍用于多条关键词命中后的候选选择实验。

## 评测记录

每题有一个预期主题。没有依据的题以空字符串标记，正确拒答得一分。下表为同一台机器上连续三轮一致的结果。

| 数据 | 原关键词 | 关键词加 BM25 | 本机混合检索 |
| --- | ---: | ---: | ---: |
| [原有 20 题](../internal/usecase/assistant/eval.json) | 20 | 20 | 20 |
| [调参 24 题](../internal/usecase/assistant/paraphrases.json) | 8 | 16 | 24 |
| [冻结参数后新增 12 题](../internal/usecase/assistant/challenge.json) | 4 | 4 | 7 |
| 合计 56 题 | 32 | 40 | 51 |

本机混合检索选对了 40 道有依据问题中的 35 道，并正确拒答全部 16 道无依据问题。其余 5 道漏答出现在新增样本中，例如「东西已经拿到了还能退吗」的第一名仅领先约 0.014。调参集参与过阈值选择，不能拿总分推断真实业务准确率。测试检查主题选择，不评判回答是否完整。

## 修改文档后如何更新

1. 在 [topics.json](../internal/usecase/assistant/topics.json) 登记资料，确保文档二级标题与标题字段完全一致。首段只写一段可公开的原文，最多 300 个 UTF-16 代码单元。
2. 在根目录执行 `node scripts/guide.mjs`。[提取脚本](../scripts/guide.mjs)只读取四份明确允许的 Markdown 文件。核对生成的 [excerpts.json](../internal/usecase/assistant/excerpts.json) 与原文。提交时一并提交，前端测试会检查两者是否一致。
3. 运行 `make guide-test`，在 web 目录运行 `npm test`。索引版本由文档内容和模型标签决定，重复建立同一版本直接复用。更换同名模型权重时需主动变更模型标签或索引版本。重启前后端以加载新资料。

实现参考 [Ollama 向量接口](https://docs.ollama.com/api/embed)、[Qwen3 Embedding 模型](https://ollama.com/library/qwen3-embedding:0.6b) 和 [pgvector 距离运算](https://github.com/pgvector/pgvector#querying)。
