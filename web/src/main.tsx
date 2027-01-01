import { TraceLab } from "./TraceLab";
import { GoLab } from "./GoLab";
import { Diagnostics } from "./Diagnostics";
import { FlashSale } from "./FlashSale";
import { ConcurrencyLab } from "./ConcurrencyLab";
import { AgentDesk } from "./AgentDesk";
import { useEffect, useState, useRef } from "react";
import { createRoot } from "react-dom/client";
import { Art, Scene, Icon } from "./art";
import { catalog, meta } from "./catalog.mjs";
import { api, demo } from "./store.mjs";
import { Workbench } from "./Workbench";
import { Assistant } from "./Assistant";
import { Learn } from "./learn";
import "./style.css";

declare const __LOCAL__: boolean;
type Product = {
  sku: string;
  name: string;
  stock: number;
  price_cents: number;
};
type Line = { sku: string; quantity: number; unit_price_cents: number };
type Delivery = {
  actor_role?: string;
  event_id: number;
  status: string;
  created_at: string;
  sent_at?: string;
  received_at?: string;
  attempts?: number;
  points: number;
  simulated?: boolean;
};
type Order = {
  events?: Delivery[];
  id: number;
  items: Line[];
  total_cents: number;
  status: string;
  created_at: string;
  expires_at: string;
  coupon: string;
};
type Cart = Record<string, number>;
const client = __LOCAL__ ? api : demo;
const money = (n: number) => "¥" + (n / 100).toFixed(2);
const states: Record<string, string> = {
  pending: "待支付",
  paid: "待发货",
  shipped: "待收货",
  completed: "已完成",
  cancelled: "已取消",
  expired: "已超时",
  returning: "退货中",
  refunded: "已退款",
};
const actions: Record<string, string> = {
  pay: "模拟支付",

  receive: "确认收货",
  return: "申请退货",

  cancel: "取消订单",
};
const flow: Record<string, string[]> = {
  pending: ["cancel", "pay"],

  shipped: ["receive"],
  completed: ["return"],
};
const pages: Record<string, string> = {
  shop: "商品选购",
  orders: "我的订单",
  merchant: "工作台",
  learn: "学习地图",
};
const roles: Record<string, string> = {
  buyer: "买家",
  merchant: "商户",
  support: "客服",
  scheduler: "系统",
};
const groups = ["全部商品", "生活好物", "数码配件", "文具图书", "我的收藏"];
function useSaved<T>(key: string, initial: T) {
  const [v, set] = useState<T>(
    () => JSON.parse(localStorage.getItem(key) ?? "null") ?? initial,
  );
  useEffect(() => {
    localStorage.setItem(key, JSON.stringify(v));
  }, [key, v]);
  return [v, set] as const;
}
function Events({ events }: { events: Delivery[] }) {
  if (!events.length) return null;
  const points = events.reduce((n, e) => n + e.points, 0);
  const simulated = events[0].simulated;
  const state = (e: Delivery) =>
    e.simulated
      ? "模拟处理"
      : e.received_at
        ? "已消费"
        : e.sent_at
          ? "已投递，待消费"
          : e.attempts
            ? "待确认或重试"
            : "等待投递";
  return (
    <details className="events">
      <summary>
        订单记录 · {events.length} 条{" "}
        <span>
          {simulated ? "演示积分" : "已入账积分"} {points > 0 ? "+" : ""}
          {points}
        </span>
      </summary>
      <p>
        {simulated
          ? "以下记录由浏览器模拟，未连接 RabbitMQ。"
          : events.some((e) => !e.received_at)
            ? "有事件待处理，请检查本机 make worker 是否运行，稍后刷新订单。"
            : "全部事件已消费。重复投递不会重复记分。"}
      </p>
      <ol>
        {events.map((e) => (
          <li key={e.event_id}>
            <div>
              <b>{states[e.status]}</b>{" "}
              <small>
                事件 #{e.event_id}
                {e.actor_role && " · " + roles[e.actor_role]}
              </small>
            </div>
            <div>
              <small>{new Date(e.created_at).toLocaleString("zh-CN")}</small>
            </div>
            <div>
              {state(e)}
              {!simulated && e.attempts
                ? " · 发送 " + e.attempts + " 次"
                : ""}{" "}
              {e.points !== 0 && (
                <b>
                  {e.points > 0 ? "+" : ""}
                  {e.points} 分
                </b>
              )}
            </div>
          </li>
        ))}
      </ol>
    </details>
  );
}

function Root() {
  const [user, set] = useSaved("shiwu-user", "alice");
  return <App key={user} user={user} switchUser={set} />;
}

function LocalTrace({ user }: { user: string }) {
  const [id, setId] = useState("");
  useEffect(() => {
    function read(event: Event) {
      const { owner, trace } = (event as CustomEvent).detail;
      if (owner === user && /^[a-f0-9]{32}$/.test(trace)) setId(trace);
    }
    window.addEventListener("shop-trace", read);
    return () => window.removeEventListener("shop-trace", read);
  }, [user]);
  return id ? (
    <p className="local-trace">
      <a
        href={"http://127.0.0.1:16686/trace/" + id}
        target="_blank"
        rel="noreferrer"
      >
        在 Jaeger 查看最近一次写请求 ↗
      </a>
    </p>
  ) : null;
}
function App({
  user,
  switchUser,
}: {
  user: string;
  switchUser: (s: string) => void;
}) {
  const [route, setRoute] = useState(location.hash.slice(1));
  const [name] = route.split("?", 1);
  const params = route.slice(name.length + 1);
  const page =
    Object.hasOwn(pages, name) ||
    name === "support" ||
    name === "assistant" ||
    name === "agent" ||
    name === "traces" ||
    name === "go-core" ||
    name === "diagnostics" ||
    name === "flash" ||
    name === "concurrency"
      ? name
      : "shop";
  const desk = page === "merchant" || page === "support";
  const [products, setProducts] = useState<Product[]>([]);
  const [orders, setOrders] = useState<Order[]>([]);
  const [cart, setCart] = useSaved<Cart>("shiwu-basket-" + user, {});
  const [favorites, fav] = useSaved<string[]>("shiwu-fav-" + user, []);
  const [query, search] = useState(""),
    [group, filter] = useState(groups[0]),
    [sort, sortBy] = useState("");
  const [status, selectStatus] = useState("");
  const [counts, setCounts] = useState<Record<string, number>>({});
  const [history, setHistory] = useState<number[]>([0]);
  const before = history[history.length - 1];
  const [next, setNext] = useState(0);
  const [loading, setLoading] = useState(true);
  function changeFilter(value: string) {
    selectStatus(value);
    setHistory([0]);
  }
  const [drawer, open] = useState(""),
    [notice, say] = useState(""),
    [error, fail] = useState("");
  const [busy, lock] = useState(false),
    [coupon, toggle] = useSaved("shiwu-coupon-" + user, false),
    [now, tick] = useState(Date.now());
  const [target, pick] = useState({ id: 0, action: "" });
  const dialog = useRef<HTMLDialogElement>(null);
  const sequence = useRef(0);
  // 一次只读取当前页面需要的数据。切换标签后，忽略先前请求的迟到响应。
  async function load() {
    const id = ++sequence.current;
    try {
      const [items, list] = await Promise.all([
        client(user, "/products", null, ""),
        page !== "orders"
          ? null
          : client(user, "/orders", { limit: 10, before, status }, ""),
      ]);
      if (id !== sequence.current) return;
      setProducts(
        catalog
          .map((row) => items.find((p: Product) => p.sku === row.sku))
          .filter(Boolean),
      );
      if (list) {
        tick(Date.now());
        setCounts(list.counts);
        setNext(list.next_before);
        setOrders(list.items);
      }
      fail("");
    } catch (e) {
      if (id === sequence.current) fail(String(e));
    } finally {
      if (id === sequence.current) setLoading(false);
    }
  }
  useEffect(() => {
    const navigate = () => {
      const route = location.hash.slice(1);
      setRoute(route);
      changeFilter("");
      open("");
      if (
        /^(merchant|support|assistant|agent|traces|go-core|diagnostics|flash|concurrency)(\?|$)/.test(
          route,
        )
      )
        say("");
      window.scrollTo(0, 0);
    };
    window.addEventListener("hashchange", navigate);
    return () => window.removeEventListener("hashchange", navigate);
  }, []);
  useEffect(() => {
    if (desk) return;
    const refresh = () => {
      if (document.hidden) return;
      tick(Date.now());
      void load();
    };
    setLoading(true);
    tick(Date.now());
    setOrders([]);
    setNext(0);
    void load();
    document.addEventListener("visibilitychange", refresh);
    window.addEventListener("storage", refresh);
    const poll = setInterval(refresh, 15000);
    return () => {
      ++sequence.current;
      clearInterval(poll);
      window.removeEventListener("storage", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [page, status, before, user]);
  useEffect(() => {
    if (drawer) dialog.current?.showModal();
    else dialog.current?.close();
  }, [drawer]);
  useEffect(() => {
    if (notice) {
      const t = setTimeout(() => say(""), 2400);
      return () => clearTimeout(t);
    }
  }, [notice]);
  const selected = products.filter((p) => cart[p.sku] > 0);
  const total = selected.reduce(
    (sum, p) => sum + cart[p.sku] * p.price_cents,
    0,
  );
  const discount = total >= 10000 && coupon ? 1000 : 0;
  const count = Object.values(cart).reduce((n, v) => n + v, 0);
  const update = (p: Product, delta: number) => {
    const n = (cart[p.sku] || 0) + delta;
    if (delta > 0 && n > p.stock) {
      say("已达到库存上限");
      return;
    }
    if (total + delta * p.price_cents < 10000) toggle(false);
    setCart({ ...cart, [p.sku]: Math.max(0, n) });
  };
  const match = products.filter(
    (p) =>
      (group === groups[0] ||
        meta[p.sku].category === group ||
        (group === groups[4] && favorites.includes(p.sku))) &&
      [p.name, p.sku, meta[p.sku].detail]
        .join(" ")
        .toLowerCase()
        .includes(query.toLowerCase().trim()),
  );
  if (sort)
    match.sort(
      (a, b) => (a.price_cents - b.price_cents) * (sort === "asc" ? 1 : -1),
    );
  // 在发送前持久化本次请求编号。断网重试或页面刷新仍使用相同编号。
  async function submit() {
    if (busy) return;
    lock(true);
    try {
      const place = drawer === "cart";
      const body = {
        items: selected.map((p) => ({ sku: p.sku, quantity: cart[p.sku] })),
        coupon: discount ? "SAVE10" : "",
      };
      const key = "shiwu-request-" + user;
      const pending = JSON.parse(localStorage.getItem(key) || "null");
      const token =
        pending?.basket === JSON.stringify(body)
          ? pending.token
          : crypto.randomUUID();
      if (place)
        localStorage.setItem(
          key,
          JSON.stringify({ token, basket: JSON.stringify(body) }),
        );
      const o = await client(
        user,
        place ? "/place" : "/orders/" + target.id + "/" + target.action,
        body,
        token,
      );
      if (place) {
        setCart({});
        toggle(false);
        localStorage.removeItem(key);
      }
      // 已在全部订单首页时，地址和筛选条件不变，需要主动刷新新订单。
      if (page === "orders" && (!place || (!before && !status))) await load();
      else changeFilter("");
      open("");
      location.hash = "orders";
      say("订单 #" + o.id + " · " + states[o.status]);
    } catch (e) {
      say(
        e instanceof TypeError ||
          (e instanceof DOMException && e.name === "TimeoutError")
          ? "网络中断，请核对订单。原样重试会沿用请求编号。"
          : e instanceof Error
            ? e.message
            : "请检查网络后重试",
      );
      await load();
    } finally {
      lock(false);
    }
  }
  const totalOrders = Object.values(counts).reduce((n, c) => n + c, 0);
  const targetOrder = orders.find((o) => o.id === target.id);
  return (
    <>
      <header>
        <div className="wrap head">
          <a className="brand" href="#shop">
            <span>
              <Icon name="bag" size={25} />
            </span>
            拾物商店
          </a>
          <nav>
            {Object.entries(pages).map(([id, title]) => (
              <a
                key={id}
                href={"#" + id}
                className={
                  page === id ||
                  ((page === "concurrency" ||
                    page === "traces" ||
                    page === "go-core" ||
                    page === "diagnostics" ||
                    page === "flash") &&
                    id === "learn") ||
                  (desk && id === "merchant") ||
                  ((page === "assistant" || page === "agent") &&
                    id === "orders")
                    ? "active"
                    : ""
                }
              >
                {title}
              </a>
            ))}
          </nav>
          <div className="tools">
            <span className="mode">{__LOCAL__ ? "本地服务" : "演示模式"}</span>
            {desk ? (
              <a className="desk-back" href="#orders">
                返回买家
              </a>
            ) : (
              <>
                {" "}
                <button
                  className="cartBtn"
                  aria-label={"购物车 " + count + " 件"}
                  onClick={() => open("cart")}
                >
                  <Icon name="cart" size={23} />
                  {count > 0 && <b>{count}</b>}
                </button>
                <button
                  className="avatar"
                  aria-label="切换账号"
                  onClick={() => open("user")}
                >
                  {user[0].toUpperCase()}
                </button>
              </>
            )}
          </div>
        </div>
      </header>
      <main className="wrap">
        {__LOCAL__ && <LocalTrace user={user} />}
        {!desk && error && (
          <p role="alert">
            {error} <button onClick={load}>重新加载</button>
          </p>
        )}
        {desk ? (
          <Workbench key={route} role={page} params={params ?? ""} />
        ) : page === "agent" ? (
          <AgentDesk key={route} user={user} params={params} />
        ) : page === "traces" ? (
          <TraceLab />
        ) : page === "go-core" ? (
          <GoLab topic={new URLSearchParams(params).get("topic")} />
        ) : page === "diagnostics" ? (
          <Diagnostics />
        ) : page === "flash" ? (
          <FlashSale
            user={user}
            price={products.find((p) => p.sku === "GO-MUG")?.price_cents}
          />
        ) : page === "concurrency" ? (
          <ConcurrencyLab
            pool={new URLSearchParams(params).get("case") === "pool"}
          />
        ) : page === "learn" ? (
          <Learn user={user} />
        ) : page === "assistant" ? (
          <section className="learn">
            <a href="#orders">← 我的订单</a>
            <Assistant user={user} />
          </section>
        ) : page === "orders" ? (
          <>
            <div className="row">
              <h1>我的订单</h1>
              <a className="desk-link" href="#flash">
                咖啡杯秒杀
              </a>
              <a className="desk-link" href="#agent">
                Agent 任务
              </a>
              <a className="desk-link" href="#assistant">
                订单助手
              </a>
              <button className="secondary" onClick={load}>
                刷新订单
              </button>
            </div>
            <div className="tabs orderFilters">
              {[["", "全部订单"], ...Object.entries(states)].map(
                ([s, title]) => (
                  <button
                    key={s}
                    className={s === status ? "chosen" : ""}
                    onClick={() => changeFilter(s)}
                  >
                    {title} {s ? counts[s] || 0 : totalOrders}
                  </button>
                ),
              )}
            </div>
            {!loading &&
              orders.map((o) => (
                <article className="order" key={o.id}>
                  <div className="row">
                    <strong>订单 #{o.id}</strong>
                    <span>
                      {new Date(o.created_at).toLocaleString("zh-CN")}
                    </span>
                    <b>{states[o.status]}</b>
                  </div>
                  {o.items.map((x) => (
                    <div className="line" key={x.sku}>
                      <div style={{ background: meta[x.sku].color }}>
                        <Art sku={x.sku} />
                      </div>
                      <strong>{meta[x.sku].name}</strong>
                      <small>× {x.quantity}</small>
                      <span>{money(x.unit_price_cents * x.quantity)}</span>
                    </div>
                  ))}
                  <div className="row bottom">
                    {o.coupon && <small>已优惠 ¥10</small>}
                    <strong>合计 {money(o.total_cents)}</strong>
                    {o.status === "pending" && (
                      <small>
                        {Math.max(
                          0,
                          Math.ceil((Date.parse(o.expires_at) - now) / 60000),
                        )}{" "}
                        分钟内支付
                      </small>
                    )}
                    {o.status === "paid" && (
                      <a className="desk-link" href={"#merchant?id=" + o.id}>
                        去商户发货 →
                      </a>
                    )}
                    {o.status === "returning" && (
                      <a className="desk-link" href={"#support?id=" + o.id}>
                        去客服退款 →
                      </a>
                    )}
                    {(o.status === "pending" || o.status === "completed") && (
                      <a className="desk-link" href={"#agent?order=" + o.id}>
                        交给 Agent 分析
                      </a>
                    )}
                    {flow[o.status]?.map((action) => (
                      <button
                        key={action}
                        className={
                          action === "cancel" ? "secondary" : "primary"
                        }
                        onClick={() => {
                          pick({ id: o.id, action });
                          open("action");
                        }}
                      >
                        {actions[action]}
                      </button>
                    ))}
                  </div>
                  <Events events={o.events || []} />
                </article>
              ))}
            {loading && (
              <p role="status" className="empty">
                加载订单中…
              </p>
            )}
            {(next > 0 || history.length > 1) && (
              <div className="row pagination">
                <button
                  className="secondary"
                  disabled={loading || history.length === 1}
                  onClick={() => {
                    setHistory(history.slice(0, -1));
                    window.scrollTo(0, 0);
                  }}
                >
                  上一页
                </button>
                <span>第 {history.length} 页</span>
                <button
                  className="secondary"
                  disabled={loading || !next}
                  onClick={() => {
                    setHistory([...history, next]);
                    window.scrollTo(0, 0);
                  }}
                >
                  下一页
                </button>
              </div>
            )}
            {!loading && !orders.length && (
              <div className="empty">
                {before
                  ? "当前页已无订单，请返回上一页。"
                  : "这里还没有" + (states[status] || "") + "订单"}{" "}
                <a href="#shop">去选商品 →</a>
              </div>
            )}
          </>
        ) : (
          <>
            <section className="hero">
              <div>
                <small>DESK COLLECTION</small>
                <h1>
                  给桌面，添点<span>灵感</span>
                </h1>
                <p>挑选日常好物，满 100 元减 10 元</p>
              </div>
              <Scene />
            </section>
            <div className="bar">
              <div className="tabs">
                {groups.map((g) => (
                  <button
                    key={g}
                    className={g === group ? "chosen" : ""}
                    onClick={() => filter(g)}
                  >
                    {g}
                  </button>
                ))}
              </div>
              <div className="filters">
                <label>
                  <Icon name="search" size={18} />
                  <input
                    type="search"
                    placeholder="搜索商品"
                    aria-label="搜索商品"
                    value={query}
                    onChange={(e) => search(e.target.value)}
                  />
                </label>
                <label>
                  <Icon name="sort" size={16} />
                  <select
                    aria-label="商品排序"
                    value={sort}
                    onChange={(e) => sortBy(e.target.value)}
                  >
                    <option value="">默认排序</option>
                    <option value="asc">价格从低到高</option>
                    <option value="desc">价格从高到低</option>
                  </select>
                </label>
              </div>
            </div>
            <div className="grid">
              {match.map((p) => {
                const m = meta[p.sku],
                  liked = favorites.includes(p.sku);
                return (
                  <article className="card" key={p.sku}>
                    <div className="picture" style={{ background: m.color }}>
                      <Art sku={p.sku} />
                      <button
                        className={liked ? "like liked" : "like"}
                        aria-label={(liked ? "取消收藏" : "收藏") + p.name}
                        aria-pressed={liked}
                        onClick={() =>
                          fav(
                            liked
                              ? favorites.filter((s) => s !== p.sku)
                              : [...favorites, p.sku],
                          )
                        }
                      >
                        <Icon name="heart" size={17} solid={liked} />
                      </button>
                    </div>
                    <div className="info">
                      <h2>{p.name}</h2>
                      <p>{m.detail}</p>
                      <div className="row">
                        <strong>{money(p.price_cents)}</strong>
                        <small>库存 {p.stock}</small>
                        <button
                          disabled={!p.stock}
                          aria-label={"加入购物车 " + p.name}
                          className="add"
                          onClick={() => {
                            update(p, 1);
                            if ((cart[p.sku] || 0) < p.stock)
                              say(p.name + " 已加入购物车");
                          }}
                        >
                          <Icon name="plus" />
                        </button>
                      </div>
                    </div>
                  </article>
                );
              })}
            </div>
            {!match.length && !error && (
              <div className="empty">
                {products.length ? "没有匹配的商品" : "正在加载商品…"}
              </div>
            )}
          </>
        )}
      </main>
      <footer className="wrap">
        <span>
          拾物商店 · {__LOCAL__ ? "Go + PostgreSQL" : "数据仅保存在本浏览器"} ·
          模拟交易
        </span>
        <a href="https://github.com/wohaidingdezhu/order-service">GitHub ↗</a>
      </footer>
      <dialog
        ref={dialog}
        onCancel={(e) => {
          e.preventDefault();
          if (!busy) open("");
        }}
        aria-label="订单操作"
      >
        <div className="row">
          <h2>
            {drawer === "cart"
              ? "购物车 · " + count
              : drawer === "user"
                ? "切换账号"
                : actions[target.action]}
          </h2>
          <button disabled={busy} aria-label="关闭" onClick={() => open("")}>
            <Icon name="close" />
          </button>
        </div>
        {drawer === "cart" ? (
          <>
            {!selected.length && <p className="empty">购物车是空的</p>}
            {selected.map((p) => (
              <div className="line" key={p.sku}>
                <div style={{ background: meta[p.sku].color }}>
                  <Art sku={p.sku} />
                </div>
                <strong>
                  {p.name}
                  <small>{money(p.price_cents)}</small>
                </strong>
                <button
                  aria-label={"减少 " + p.name}
                  onClick={() => update(p, -1)}
                  disabled={busy}
                >
                  <Icon name="minus" size={16} />
                </button>
                {cart[p.sku]}
                <button
                  aria-label={"增加 " + p.name}
                  onClick={() => update(p, 1)}
                  disabled={busy || cart[p.sku] >= p.stock}
                >
                  <Icon name="plus" size={16} />
                </button>
              </div>
            ))}
            {selected.length > 0 && (
              <>
                <label className="coupon">
                  <input
                    type="checkbox"
                    checked={!!discount}
                    disabled={busy || total < 10000}
                    onChange={(e) => toggle(e.target.checked)}
                  />{" "}
                  满 100 元减 10 元
                  {total < 10000 ? " · 还差 " + money(10000 - total) : ""}
                </label>
                <div className="row">
                  <span>合计 {money(total - discount)}</span>
                  <button className="primary" disabled={busy} onClick={submit}>
                    提交订单 <Icon name="arrow" size={17} />
                  </button>
                </div>
                <p>下单后保留库存 15 分钟，超时自动关闭。</p>
              </>
            )}
          </>
        ) : drawer === "user" ? (
          <>
            <p>
              {__LOCAL__
                ? "连接本机 Go 服务，使用两个测试账号。"
                : "演示订单仅在本浏览器保存。两个账号共享库存，订单与购物车分别保存。"}
            </p>
            {["alice", "bob"].map((u) => (
              <button
                key={u}
                className={u === user ? "primary" : "secondary"}
                onClick={() => {
                  open("");
                  switchUser(u);
                }}
              >
                {u === "alice" ? "Alice" : "Bob"}{" "}
                {user === u && <Icon name="check" />}
              </button>
            ))}
          </>
        ) : drawer === "action" && targetOrder ? (
          <>
            <p>
              订单 #{target.id} · {money(targetOrder.total_cents)}
            </p>
            <p>
              {target.action === "cancel"
                ? "取消后会释放库存，订单不能恢复。"
                : "仅模拟业务流程，不产生真实交易。"}
            </p>
            <button className="primary" onClick={submit} disabled={busy}>
              确定{actions[target.action]}
            </button>
          </>
        ) : null}
        {notice && <p role="status">{notice}</p>}
      </dialog>
      {notice && !drawer && (
        <div className="toast" role="status">
          {notice}
        </div>
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(<Root />);
