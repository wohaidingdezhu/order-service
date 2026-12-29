import { useState, useEffect, useRef } from "react";
import { api, demo } from "./store.mjs";
import { meta } from "./catalog.mjs";
import { Art } from "./art";

declare const __LOCAL__: boolean;
const client = __LOCAL__ ? api : demo;
type Task = {
  id: number;
  items: { sku: string; quantity: number }[];
  total_cents: number;
  status: string;
};

// 工作台与买家的订单列表分开加载。切换角色时重新挂载，旧任务和确认框不会带到下一个角色。
export function Workbench({ role }: { role: string }) {
  const ship = role === "merchant",
    label = ship ? "模拟发货" : "模拟退款";
  const [tasks, setTasks] = useState<Task[]>([]),
    [target, select] = useState<Task | null>(null);
  const [busy, lock] = useState(false),
    [loading, wait] = useState(true);
  const [message, report] = useState(""),
    [error, fail] = useState("");
  const dialog = useRef<HTMLDialogElement>(null);
  const sequence = useRef(0);
  async function load() {
    const id = ++sequence.current;
    wait(true);
    try {
      const list = await client(role, "/tasks", null, "");
      if (sequence.current === id) {
        setTasks(list.items);
        fail("");
      }
    } catch (e) {
      if (sequence.current === id)
        fail(e instanceof Error ? e.message : "无法读取待办");
    } finally {
      if (sequence.current === id) wait(false);
    }
  }
  useEffect(() => {
    void load();
    const refresh = () => {
      if (!document.hidden) void load();
    };
    window.addEventListener("storage", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      sequence.current++;
      window.removeEventListener("storage", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, []);
  useEffect(() => {
    if (target) dialog.current?.showModal();
    else dialog.current?.close();
  }, [target]);
  async function submit() {
    if (!target || busy) return;
    lock(true);
    try {
      const result = await client(
        role,
        "/orders/" + target.id + (ship ? "/ship" : "/refund"),
        null,
        "",
      );
      report(
        "订单 #" +
          result.id +
          (ship ? " 已发货，等待买家收货。" : " 已退款，库存已回补。"),
      );
      select(null);
      await load();
    } catch (e) {
      select(null);
      report(e instanceof Error ? e.message : "请求失败，请刷新待办后核对");
      await load();
    } finally {
      lock(false);
    }
  }
  return (
    <section className="workbench">
      <div className="row">
        <h1>商店工作台</h1>
        <button className="secondary" onClick={load} disabled={loading || busy}>
          刷新待办
        </button>
      </div>
      <div className="desk-switch">
        <a href="#merchant" aria-current={ship ? "page" : undefined}>
          商户 · 待发货
        </a>
        <a href="#support" aria-current={!ship ? "page" : undefined}>
          客服 · 待退款
        </a>
      </div>
      <p>
        当前演示{ship ? "商户" : "客服"}身份，显示全店最早的 20 笔
        {ship ? "已支付" : "退货中"}订单。操作仅用于练习。
      </p>
      {message && (
        <div className="desk-result" role="status">
          {message} <a href="#orders">返回我的订单 →</a>
        </div>
      )}
      {error ? (
        <p role="alert">{error}</p>
      ) : loading ? (
        <p className="empty" role="status">
          正在读取待办…
        </p>
      ) : tasks.length ? (
        tasks.map((o) => (
          <article className="order" key={o.id}>
            <div className="row">
              <strong>订单 #{o.id}</strong>
              <b>{ship ? "待发货" : "退货中"}</b>
            </div>
            {o.items.map((x) => (
              <div className="line" key={x.sku}>
                <div style={{ background: meta[x.sku].color }}>
                  <Art sku={x.sku} />
                </div>
                <strong>{meta[x.sku].name}</strong>
                <span>× {x.quantity}</span>
              </div>
            ))}
            <div className="row bottom">
              <strong>实付 ¥{(o.total_cents / 100).toFixed(2)}</strong>
              <button
                className="primary"
                disabled={busy}
                onClick={() => select(o)}
              >
                {label}
              </button>
            </div>
          </article>
        ))
      ) : (
        <div className="empty">
          暂无{ship ? "待发货" : "待退款"}订单。
          {ship
            ? "完成模拟支付后，订单会出现在这里。"
            : "买家确认收货并申请退货后，订单会出现在这里。"}{" "}
          <a href="#orders">查看我的订单 →</a>
        </div>
      )}
      <dialog
        ref={dialog}
        aria-label={label}
        onCancel={(e) => {
          e.preventDefault();
          if (!busy) select(null);
        }}
      >
        {target && (
          <>
            <h2>
              {label} · 订单 #{target.id}
            </h2>
            <p>
              {ship
                ? "确认商品和数量后，订单将转为待收货。"
                : "确认已验收退货，将退回整单实付金额并恢复库存。"}
              本次操作不产生真实交易。
            </p>
            <button
              className="secondary"
              disabled={busy}
              onClick={() => select(null)}
            >
              返回
            </button>
            <button className="primary" disabled={busy} onClick={submit}>
              确定{label}
            </button>
          </>
        )}
      </dialog>
    </section>
  );
}
