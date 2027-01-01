import { flashDemo } from "./flash.mjs";
import { workflow } from "./workflow.mjs";
import { catalog } from "./catalog.mjs";

export const storageKey = "shiwu-store-v1";
export const initial = () => ({
  products: structuredClone(catalog),
  orders: [],
  next: 1,
});

// 演示站只记录实际发生过的状态，不为升级前的历史订单补造事件。
function record(db, order, role = "buyer") {
  db.nextEvent ??= 1;
  order.events ??= [];
  // 老版本的订单没有积分流水，退款只能扣回实际发放过的分数。
  let points = 0;
  if (order.status === "completed")
    points = Math.floor(order.total_cents / 100);
  if (order.status === "refunded") {
    const award = order.events.find((e) => e.status === "completed");
    if (award) points = -award.points;
  }
  order.events.push({
    event_id: db.nextEvent++,
    actor_role: role,
    status: order.status,
    created_at: new Date().toISOString(),
    points,
    simulated: true,
  });
}

export function paginate(orders, { before = 0, status = "", limit = 10 } = {}) {
  const counts = {},
    items = [];
  for (const o of orders) {
    counts[o.status] = (counts[o.status] || 0) + 1;
    if (
      items.length <= limit &&
      (!before || o.id < before) &&
      (!status || o.status === status)
    )
      items.push(o);
  }
  const next_before = items.length > limit ? items[limit - 1].id : 0;
  return { items: items.slice(0, limit), next_before, counts };
}

// 演示模式在一次读写中一起更新订单和库存。线上没有服务器和真实付款。
export function transact(db, owner, path, body, key) {
  for (const o of db.orders) {
    if (o.status === "pending" && Date.parse(o.expires_at) <= Date.now()) {
      o.status = "expired";
      record(db, o, "scheduler");
      for (const line of o.items)
        db.products.find((p) => p.sku === line.sku).stock += line.quantity;
    }
  }
  const staff = owner === "merchant" || owner === "support";
  if (!staff && owner !== "alice" && owner !== "bob") throw Error("未知身份");
  if (path === "/flash")
    return flashDemo(db, owner, body, (basket, request) =>
      transact(db, owner, "/place", basket, request),
    );
  if (path.startsWith("/agent/runs"))
    return workflow(db, owner, path, body, (next) =>
      transact(db, owner, next, null, ""),
    );
  if (path === "/tasks") {
    if (!staff) throw Error("当前角色无权查看待办");
    const status = owner === "merchant" ? "paid" : "returning";
    const { after = 0, id = 0, limit = 20 } = body ?? {};
    if (
      ![after, id, limit].every(Number.isSafeInteger) ||
      after < 0 ||
      id < 0 ||
      limit < 1 ||
      limit > 50 ||
      (id && after) ||
      (body &&
        (Object.keys(body).some((k) => !["after", "id", "limit"].includes(k)) ||
          ("id" in body && (!id || "after" in body))))
    )
      throw Error("请检查单号与分页参数");
    // 演示库按新到旧保存。由末尾向前扫描，最多构造一页结果，不复制整段历史。
    const items = [];
    for (let i = db.orders.length - 1; i >= 0; i--) {
      const o = db.orders[i];
      if (o.status !== status || o.id <= after || (id && o.id !== id)) continue;
      if (items.length === limit) return { items, next_after: items.at(-1).id };
      items.push({
        id: o.id,
        items: o.items,
        total_cents: o.total_cents,
        status: o.status,
      });
      if (id) break;
    }
    return { items, next_after: 0 };
  }
  if (staff && !path.startsWith("/orders/"))
    throw Error("当前角色无权执行此操作");
  if (path === "/products") return db.products;
  if (path === "/orders") return db.orders.filter((x) => x.owner === owner);
  if (path === "/place") {
    const { items, coupon } = body;
    if (
      !key ||
      !items.length ||
      items.length > 20 ||
      new Set(items.map((x) => x.sku)).size !== items.length ||
      !["", "SAVE10"].includes(coupon)
    )
      throw Error("请检查商品和优惠券");
    const old = db.orders.find((o) => o.owner === owner && o.key === key);
    if (old) {
      if (
        old.coupon !== coupon ||
        items.length !== old.items.length ||
        items.some(
          (x) =>
            !old.items.some(
              (y) => y.sku === x.sku && y.quantity === x.quantity,
            ),
        )
      )
        throw Error("请求编号已用于其他订单");
      return old;
    }
    let total = 0;
    // 先检查整张购物车。任意一行校验失败，其他商品也不扣库存。
    const snapshots = items.map(({ sku, quantity }) => {
      const p = db.products.find((p) => p.sku === sku);
      if (
        !p ||
        !Number.isInteger(quantity) ||
        quantity < 1 ||
        quantity > 100 ||
        p.stock < quantity
      )
        throw Error("库存不足，请调整商品数量");
      total += p.price_cents * quantity;
      return { sku, quantity, unit_price_cents: p.price_cents };
    });
    if (coupon && total < 10000) throw Error("满 100 元才能使用优惠券");
    const o = {
      id: db.next++,
      owner,
      key,
      items: snapshots,
      coupon,
      total_cents: total - (coupon ? 1000 : 0),
      status: "pending",
      created_at: new Date().toISOString(),
      expires_at: new Date(Date.now() + 900000).toISOString(),
    };
    for (const x of items)
      db.products.find((p) => p.sku === x.sku).stock -= x.quantity;
    db.orders.unshift(o);
    record(db, o);
    return o;
  }
  const [, , id, action] = path.split("/");
  const required =
    action === "ship" ? "merchant" : action === "refund" ? "support" : "buyer";
  const role = staff ? owner : "buyer";
  if (required !== role) throw Error("当前角色无权执行此操作");
  const o = db.orders.find(
    (x) => (staff || x.owner === owner) && x.id === Number(id),
  );
  if (!o) throw Error("订单不存在");
  const [from, to] =
    {
      pay: ["pending", "paid"],
      cancel: ["pending", "cancelled"],
      ship: ["paid", "shipped"],
      receive: ["shipped", "completed"],
      return: ["completed", "returning"],
      refund: ["returning", "refunded"],
    }[action] || [];
  if (staff && o.status !== from && o.status !== to) throw Error("订单不存在");
  if (
    o.status === to ||
    o.status === "expired" ||
    (action === "pay" &&
      ["shipped", "completed", "returning", "refunded"].includes(o.status))
  )
    return staff ? { id: o.id, status: o.status } : o;
  if (o.status !== from) throw Error("订单状态已变化，请刷新查看");
  if (["cancel", "refund"].includes(action))
    for (const x of o.items)
      db.products.find((p) => p.sku === x.sku).stock += x.quantity;
  o.status = to;
  record(db, o, role);
  return staff ? { id: o.id, status: o.status } : o;
}

export async function demo(owner, path, body, key) {
  const run = () => {
    const db = JSON.parse(localStorage.getItem(storageKey)) ?? initial();
    const before = JSON.stringify(db);
    const result = transact(db, owner, path, body, key);
    if (JSON.stringify(db) !== before)
      localStorage.setItem(storageKey, JSON.stringify(db));
    return path === "/orders" ? paginate(result, body || {}) : result;
  };
  // 同一浏览器的多个标签页共用一把锁。
  return navigator.locks ? navigator.locks.request(storageKey, run) : run();
}

// 本地开发服务器为允许的请求附加令牌，React 无法读取 .env。
export async function api(owner, path, body, key) {
  const place = path === "/place";
  const command = path.startsWith("/agent/runs") || path === "/flash";
  const read =
    (command && !body) ||
    path === "/products" ||
    path === "/orders" ||
    path === "/tasks";
  const fetchPage = async (suffix) => {
    const response = await fetch(
      (path === "/products" ? "/v1" : "/v2") +
        (place ? "/orders" : path) +
        suffix,
      {
        method: read ? "GET" : "POST",
        headers: {
          "X-Shop-User": owner,
          ...(command ? { "Content-Type": "application/json" } : {}),
          ...(place
            ? { "Idempotency-Key": key, "Content-Type": "application/json" }
            : {}),
        },
        body: place || (command && !read) ? JSON.stringify(body) : undefined,
        signal: AbortSignal.timeout(command ? 20000 : 10000),
      },
    );
    // 只通知当前标签页。仅对写操作保留一个追踪入口，后台刷新不能覆盖它。
    const trace = response.headers.get("X-Trace-ID");
    if (!read && trace && /^[a-f0-9]{32}$/.test(trace)) {
      window.dispatchEvent(
        new CustomEvent("shop-trace", { detail: { owner, trace } }),
      );
    }
    const data = await response.json();
    if (!response.ok) throw Error(data.message || "请求失败");
    return data;
  };
  if (path !== "/orders" && path !== "/tasks") return fetchPage("");
  // 状态计数由数据库统一返回，不需要为了标签数字拉取整段历史。
  return fetchPage("?" + new URLSearchParams(body).toString());
}
