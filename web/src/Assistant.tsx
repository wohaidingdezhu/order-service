import { useEffect, useRef, useState } from "react";
import { queryAPI, queryDemo } from "./assistant.mjs";
import { catalog, meta } from "./catalog.mjs";

declare const __LOCAL__: boolean;
type Entry = { kind: string; text: string; source?: string };
type Query = { intent: string; sku?: string };
const ask = __LOCAL__ ? queryAPI : queryDemo;

export function Assistant({ user }: { user: string }) {
  const [sku, pick] = useState("GO-MUG");
  const [last, setLast] = useState<Query | null>(null);
  const [events, setEvents] = useState<Entry[]>([]);
  const [status, show] = useState(""),
    [busy, lock] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      active.current?.abort();
      active.current = null;
    },
    [],
  );
  function stop() {
    active.current?.abort();
    active.current = null;
    lock(false);
    show("已停止，下方只保留停止前收到的内容。");
  }
  async function run(q: Query) {
    active.current?.abort();
    const c = new AbortController();
    active.current = c;
    setLast(q);
    setEvents([]);
    lock(true);
    show("查询中…");
    const timer = setTimeout(() => c.abort(), 10000);
    try {
      await ask(
        user,
        q,
        (e: Entry) => {
          if (active.current !== c || c.signal.aborted) return;
          if (e.kind === "done") show(e.text);
          else if (e.kind === "denied") show(e.text);
          else setEvents((old) => [...old, e]);
        },
        c.signal,
      );
    } catch (e) {
      if (active.current === c)
        show(
          c.signal.aborted
            ? "请求超时，请重新查询。"
            : e instanceof Error
              ? e.message
              : "查询失败",
        );
    } finally {
      clearTimeout(timer);
      if (active.current === c) {
        active.current = null;
        lock(false);
      }
    }
  }
  return (
    <article className="lesson assistant">
      <div className="row">
        <h2>订单助手 · 只读工具</h2>
        <span className="agent-mode">
          {__LOCAL__ ? "本机 SSE" : "浏览器模拟"}
        </span>
      </div>
      <p>
        当前买家 {user === "bob" ? "Bob" : "Alice"}
        。按固定规则调用工具，不接入大模型。选一件商品，观察每步调用和数据来源。
      </p>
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
          onClick={() => run({ intent: "overview", sku })}
        >
          查库存和待付款
        </button>
      </div>
      <div className="tabs">
        <button disabled={busy} onClick={() => run({ intent: "stock", sku })}>
          只查库存
        </button>
        <button disabled={busy} onClick={() => run({ intent: "pending" })}>
          我的待付款
        </button>
        <button disabled={busy} onClick={() => run({ intent: "pay" })}>
          替我付款
        </button>
      </div>
      {last && (
        <section className="agent-log" aria-label="工具记录">
          {events.map((e, i) => (
            <div key={i} className={"agent-" + e.kind}>
              <small>
                {e.kind === "tool"
                  ? "调用 " + (Math.floor(i / 2) + 1)
                  : e.source}
              </small>
              <span>{e.text}</span>
            </div>
          ))}
          <div className="row">
            <span role="status">{status}</span>
            {busy ? (
              <button className="secondary" onClick={stop}>
                停止查询
              </button>
            ) : (
              <button className="secondary" onClick={() => run(last)}>
                重新查询{last.sku ? " · " + meta[last.sku].name : ""}
              </button>
            )}
          </div>
        </section>
      )}
      <details>
        <summary>为什么可以查订单，却不能付款？</summary>
        <p>
          助手只拿到库存和待付款汇总两个查询函数。买家身份从会话读取，不能在工具参数里改成别人的账号。单独隐藏支付按钮仍然可能让写入请求通过。
        </p>
        <pre>
          {
            "// 每完成一步就检查请求是否已经取消。\nif err := ctx.Err(); err != nil {\n    return err // 不再执行下一次查询\n}"
          }
        </pre>
        <p>
          运行 <code>go test -race ./internal/usecase/assistant</code>
          ，观察取消后第二个工具是否被跳过。
        </p>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/assistant.md">
          查看 SSE 调用链和测试 ↗
        </a>
      </details>
    </article>
  );
}
