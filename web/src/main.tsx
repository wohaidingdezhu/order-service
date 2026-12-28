import { useEffect, useState, useRef } from "react";
import { createRoot } from "react-dom/client";
import { Art, Scene, Icon } from "./art";
import { catalog, meta } from "./catalog.mjs";
import { api, demo } from "./store.mjs";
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
type Order = {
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
  ship: "模拟发货",
  receive: "确认收货",
  return: "申请退货",
  refund: "模拟退款",
  cancel: "取消订单",
};
const flow: Record<string, string[]> = {
  pending: ["cancel", "pay"],
  paid: ["ship"],
  shipped: ["receive"],
  completed: ["return"],
  returning: ["refund"],
};
const pages: Record<string, string> = {
  shop: "商品选购",
  orders: "我的订单",
  learn: "学习地图",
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
function Root() {
  const [user, set] = useSaved("shiwu-user", "alice");
  return <App key={user} user={user} switchUser={set} />;
}

function App({
  user,
  switchUser,
}: {
  user: string;
  switchUser: (s: string) => void;
}) {
  const [page, setPage] = useState(location.hash.slice(1) || "shop");
  const [products, setProducts] = useState<Product[]>([]);
  const [orders, setOrders] = useState<Order[]>([]);
  const [cart, setCart] = useSaved<Cart>("shiwu-basket-" + user, {});
  const [favorites, fav] = useSaved<string[]>("shiwu-fav-" + user, []);
  const [query, search] = useState(""),
    [group, filter] = useState(groups[0]),
    [sort, sortBy] = useState("");
  const [status, selectStatus] = useState("");
  const [drawer, open] = useState(""),
    [notice, say] = useState(""),
    [error, fail] = useState("");
  const [busy, lock] = useState(false),
    [coupon, toggle] = useSaved("shiwu-coupon-" + user, false),
    [now, tick] = useState(Date.now());
  const [target, pick] = useState({ id: 0, action: "" });
  const dialog = useRef<HTMLDialogElement>(null);
  const sequence = useRef(0);
  async function load() {
    const id = ++sequence.current;
    try {
      const [items, list] = await Promise.all([
        client(user, "/products", null, ""),
        client(user, "/orders", null, ""),
      ]);
      if (id !== sequence.current) return;
      setProducts(
        catalog
          .map((row) => items.find((p: Product) => p.sku === row.sku))
          .filter(Boolean),
      );
      setOrders(list);
      fail("");
    } catch (e) {
      fail(String(e));
    }
  }
  useEffect(() => {
    const go = () => {
      setPage(location.hash.slice(1) || "shop");
      open("");
      window.scrollTo(0, 0);
    };
    const refresh = () => {
      void load();
    };
    refresh();
    window.addEventListener("hashchange", go);
    window.addEventListener("storage", refresh);
    const timer = setInterval(() => tick(Date.now()), 15000);
    const poll = setInterval(refresh, 15000);
    return () => {
      clearInterval(timer);
      clearInterval(poll);
      window.removeEventListener("hashchange", go);
      window.removeEventListener("storage", refresh);
    };
  }, []);
  useEffect(() => {
    if (drawer) dialog.current?.showModal();
    else dialog.current?.close();
  }, [drawer]);
  useEffect(() => {
    if (notice) {
      const t = setTimeout(() => say(""), 3200);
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
      await load();
      selectStatus("");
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
  const filtered = orders.filter((o) => !status || status === o.status);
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
                className={page === id ? "active" : ""}
              >
                {title}
              </a>
            ))}
          </nav>
          <div className="tools">
            <span className="mode">{__LOCAL__ ? "本地服务" : "演示模式"}</span>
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
          </div>
        </div>
      </header>
      <main className="wrap">
        {error && (
          <p role="alert">
            {error} <button onClick={load}>重新加载</button>
          </p>
        )}
        {page === "learn" ? (
          <Learn products={products} orders={orders} />
        ) : page === "orders" ? (
          <>
            <div className="row">
              <h1>我的订单</h1>
              <button className="secondary" onClick={load}>
                刷新订单
              </button>
            </div>
            <div className="tabs">
              {[["", "全部订单"], ...Object.entries(states)].map(
                ([s, title]) => (
                  <button
                    key={s}
                    className={s === status ? "chosen" : ""}
                    onClick={() => selectStatus(s)}
                  >
                    {title} {orders.filter((o) => !s || o.status === s).length}
                  </button>
                ),
              )}
            </div>
            {filtered.map((o) => (
              <article className="order" key={o.id}>
                <div className="row">
                  <strong>订单 #{o.id}</strong>
                  <span>{new Date(o.created_at).toLocaleString("zh-CN")}</span>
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
                  {flow[o.status]?.map((action) => (
                    <button
                      key={action}
                      className={action === "cancel" ? "secondary" : "primary"}
                      onClick={() => {
                        pick({ id: o.id, action });
                        open("action");
                      }}
                    >
                      {actions[action]}
                    </button>
                  ))}
                </div>
              </article>
            ))}
            {!filtered.length && (
              <div className="empty">
                这里还没有{states[status]}订单 <a href="#shop">去选商品 →</a>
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
                : target.action === "refund"
                  ? "模拟商家验收退货，原路退款并回补库存。"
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
