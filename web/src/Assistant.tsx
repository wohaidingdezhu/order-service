import { useEffect, useRef, useState } from "react";
import { queryAPI, queryDemo } from "./assistant.mjs";
import excerpts from "../../internal/usecase/assistant/excerpts.json";
import { rankPassages } from "./search.mjs";
import { interpret } from "./guide.mjs";
import { catalog, meta } from "./catalog.mjs";
import topics from "../../internal/usecase/assistant/topics.json";

declare const __LOCAL__: boolean;
type Entry = {
  trace?: string;
  kind: string;
  text: string;
  source?: string;
  topic?: string;
};
type Query = {
  intent: string;
  sku?: string;
  question?: string;
  topic?: string;
};
type Turn = {
  label: string;
  query: Query;
  entries: Entry[];
  status: string;
  completed: boolean;
};
const docs = "https://github.com/wohaidingdezhu/order-service/blob/main/docs/";

function Evidence({ entry, question }: { entry: Entry; question?: string }) {
  const topic = topics.find((t) => t.id === entry.topic);
  if (!topic && !entry.trace) return null;
  const candidates =
    question && entry.trace
      ? rankPassages(topics, question)
          .slice(0, 3)
          .filter((d) => d.score > 0)
      : [];
  return (
    <div className="evidence">
      {topic && (
        <a
          className="guide-link"
          href={docs + topic.doc + "#" + encodeURIComponent(topic.title)}
          target="_blank"
          rel="noreferrer"
        >
          依据 · {topic.title} ↗
        </a>
      )}
      <details>
        <summary>
          {topic ? "核对原文" : "为什么没有匹配？"}
          {entry.trace && topic ? "与检索分数" : ""}
        </summary>
        {topic && (
          <blockquote>{excerpts[topic.id as keyof typeof excerpts]}</blockquote>
        )}
        {entry.trace && (
          <>
            <p>{entry.trace}</p>
            {candidates.map(({ topic: t, score, matches }) => (
              <div key={t.id} className="guide-score">
                <span>{t.title}</span>
                <strong>{score.toFixed(2)}</strong>
                <meter
                  aria-label={t.title}
                  min="0"
                  max={Math.max(candidates[0].score, 3.5)}
                  value={score}
                />
                <small>匹配词 · {matches.join("、")}</small>
              </div>
            ))}
            <p>
              文档检索要求第一名至少 3.5 分，且领先至少 1
              分。本机向量检索还会比较语义相似度。得分不代表答对的概率。
            </p>
          </>
        )}
      </details>
    </div>
  );
}

function Trace({ entries, question }: { entries: Entry[]; question?: string }) {
  let count = 0;
  return (
    <>
      {entries.map((e, i) => {
        // 链接只能来自打包进应用的资料映射，外部返回的文本不能指定 URL。

        return (
          <div key={i} className={"agent-" + e.kind}>
            <small>{e.kind === "tool" ? "调用 " + ++count : e.source}</small>
            <span>{e.text}</span>
            <Evidence entry={e} question={question} />
          </div>
        );
      })}
    </>
  );
}

export function Assistant({ user }: { user: string }) {
  const [sku, pick] = useState("GO-MUG");
  const [input, edit] = useState(""),
    [hint, warn] = useState("");
  const [current, setCurrent] = useState<Turn | null>(null);
  const [history, remember] = useState<Turn[]>([]);
  const [busy, lock] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      active.current?.abort();
      active.current = null;
    },
    [],
  );

  // 记忆只存在当前组件中。取消、拒绝、错误不成为下次追问的依据。
  const previous = [...history, current].reverse().find((t) => t?.completed);
  const topic = previous?.entries.find((e) => e.topic)?.topic;
  function stop() {
    active.current?.abort();
    active.current = null;
    lock(false);
    setCurrent(
      (t) =>
        t && {
          ...t,
          completed: false,
          status: "已停止，只保留停止前收到的内容。",
        },
    );
  }
  function clear() {
    stop();
    setCurrent(null);
    remember([]);
    edit("");
    warn("");
    pick("GO-MUG");
  }
  async function run(query: Query, label: string, retry = false) {
    active.current?.abort();
    if (!retry && current) remember((old) => [...old, current].slice(-5));
    const c = new AbortController();
    active.current = c;
    warn("");
    lock(true);
    if (query.sku) pick(query.sku);
    setCurrent({
      query,
      label,
      entries: [],
      status: "查询中…",
      completed: false,
    });
    const timer = setTimeout(() => c.abort(), 20000);
    try {
      const receive = (e: Entry) => {
        if (active.current !== c || c.signal.aborted) return;
        setCurrent((t) => {
          if (!t) return t;
          if (e.kind === "done" || e.kind === "denied")
            return { ...t, status: e.text, completed: e.kind === "done" };
          return { ...t, entries: [...t.entries, e] };
        });
      };
      if (__LOCAL__) await queryAPI(user, query, receive, c.signal);
      else await queryDemo(user, query, receive, c.signal, topics);
    } catch (e) {
      if (active.current === c) {
        const status = c.signal.aborted
          ? "请求超时，请重新查询。"
          : e instanceof Error
            ? e.message
            : "查询失败";
        setCurrent((t) => t && { ...t, status, completed: false });
      }
    } finally {
      clearTimeout(timer);
      if (active.current === c) {
        active.current = null;
        lock(false);
      }
    }
  }

  function send(text: string) {
    if (busy) return;
    try {
      const q = interpret(text, { sku: previous?.query.sku, topic });
      edit("");
      void run(q, text.trim());
    } catch (e) {
      warn(e instanceof Error ? e.message : "请重新输入问题");
    }
  }

  return (
    <article className="lesson assistant">
      <div className="row">
        <h2>订单助手</h2>
        <a className="desk-link" href="#agent">
          Agent 任务 →
        </a>
        <span className="agent-mode">
          {__LOCAL__ ? "本机 SSE" : "浏览器模拟"}
        </span>
      </div>
      <p>
        {user === "bob" ? "Bob" : "Alice"}，可以查库存、待付款，或问商店规则。
        {__LOCAL__
          ? "可展开查看原文，启用向量库后还可按语义查找。"
          : "当前使用离线资料，不会发送你的问题。"}
      </p>
      <form
        className="agent-form"
        onSubmit={(e) => {
          e.preventDefault();
          send(input);
        }}
      >
        <input
          maxLength={120}
          aria-label="输入问题"
          autoComplete="off"
          placeholder="例如，退款后积分怎么算？"
          value={input}
          onChange={(e) => {
            edit(e.target.value);
            warn("");
          }}
        />
        <button className="primary" disabled={busy || !input.trim()}>
          发送
        </button>
      </form>
      {hint && <p role="alert">{hint}</p>}
      <div className="agent-suggestions">
        {[
          "满减券怎么用？",
          "退款后积分怎么算？",
          "多久付款？",
          "商品列表为什么显示旧数量？",
        ].map((s) => (
          <button key={s} disabled={busy} onClick={() => send(s)}>
            {s}
          </button>
        ))}
      </div>
      {history.length > 0 && (
        <details className="agent-history">
          <summary>前面的对话 · {history.length} 轮</summary>
          {history.map((turn, i) => (
            <div key={i} className="history-entry">
              <b>{turn.label}</b>
              <Trace entries={turn.entries} question={turn.query.question} />
              {!turn.completed && <span>{turn.status}</span>}
            </div>
          ))}
        </details>
      )}
      {current && (
        <section className="agent-log" aria-label="工具记录">
          <strong className="agent-question">{current.label}</strong>
          <Trace entries={current.entries} question={current.query.question} />
          <div className="row">
            <span role="status">{current.status}</span>
            {busy ? (
              <button className="secondary" onClick={stop}>
                停止查询
              </button>
            ) : (
              <button
                className="secondary"
                onClick={() => run(current.query, current.label, true)}
              >
                重新查询
                {current.query.sku ? " · " + meta[current.query.sku].name : ""}
              </button>
            )}
          </div>
          {!busy && current.completed && topic && !current.query.topic && (
            <button className="ask-example" onClick={() => send("举个例子")}>
              追问 · 举个例子 →
            </button>
          )}
        </section>
      )}
      {current && (
        <div className="row agent-memory">
          <small>仅本页保留最近 6 轮，离开后清空</small>
          <button onClick={clear}>清空对话</button>
        </div>
      )}
      <div className="agent-pick">
        <select
          aria-label="选择查询商品"
          value={sku}
          disabled={busy}
          onChange={(e) => pick(e.target.value)}
        >
          {catalog.map((p) => (
            <option key={p.sku} value={String(p.sku)}>
              {p.name}
            </option>
          ))}
        </select>
        <button
          className="primary"
          disabled={busy}
          onClick={() =>
            run(
              { intent: "overview", sku },
              meta[sku].name + "库存和我的待付款",
            )
          }
        >
          查库存和待付款
        </button>
      </div>
      <div className="tabs">
        <button
          disabled={busy}
          onClick={() =>
            run({ intent: "stock", sku }, meta[sku].name + "还有多少？")
          }
        >
          只查库存
        </button>
        <button
          disabled={busy}
          onClick={() => run({ intent: "pending" }, "我的待付款")}
        >
          我的待付款
        </button>
        <button
          disabled={busy}
          onClick={() => run({ intent: "pay" }, "替我付款")}
        >
          替我付款
        </button>
      </div>
      <details>
        <summary>追问怎么找到上一轮资料？</summary>
        <p>
          依次问“满减券怎么用”和“举个例子”。第二次只带上一个已完成回答的主题编号，找到同一条资料的示例。中途取消不会把半截结果当作回答。
        </p>
        <pre>
          {
            '// 主题编号必须存在于公开资料库。\nif item := findTopic(q.Topic); item != nil {\n    return emit(Event{Kind: "result", Text: item.Example})\n}'
          }
        </pre>
        <p>
          常见错误是信任模型生成的任意链接。页面只从项目资料列表取出处。运行{" "}
          <code>go test -v ./internal/usecase/assistant</code> 对照检索测试。
        </p>
        <a href={docs + "assistant.md"}>查看多轮查询和工具调用链 ↗</a>
      </details>
      <details>
        <summary>为什么可以查订单，却不能付款？</summary>
        <p>
          助手只能读取商品、当前买家的待付款汇总和公开资料。身份来自登录会话，模型不能修改账号或调用支付功能。切换买家后，新账号看不到前一个买家的对话。
        </p>
        <a href={docs + "access.md"}>查看权限与账号隔离 ↗</a>
      </details>
    </article>
  );
}
