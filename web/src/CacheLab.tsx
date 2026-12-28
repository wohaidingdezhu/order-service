import { useState } from "react";

// 这是可重复的小实验。浏览器演示只改变下方三个数字，不会创建真实订单。
export function CacheLab({ local }: { local: boolean }) {
  const [stock, setStock] = useState(10);
  const [cached, setCached] = useState<number | null>(null);
  const [reads, setReads] = useState(0);
  const [offline, toggle] = useState(false);
  const [note, show] = useState(
    "先读两次库存，再购买一件，观察数据库被查询了几次。",
  );
  const [actual, setActual] = useState("");
  const [waiting, wait] = useState(false);
  function read() {
    if (!offline && cached !== null) {
      show("HIT · 命中缓存，直接返回 " + cached + " 件，不再查询数据库。");
      return;
    }
    setReads((n) => n + 1);
    if (offline) {
      show("BYPASS · Redis 不可用，直接从数据库读到 " + stock + " 件。");
      return;
    }
    setCached(stock);
    show("MISS · 缓存没有结果。从数据库读到 " + stock + " 件，并写入缓存。");
  }
  function buy() {
    setStock((n) => n - 1);
    if (offline) {
      show("数据库已扣减。Redis 离线时无法删除旧值，展示库存可能短暂滞后。");
      return;
    }
    setCached(null);
    show("库存已扣减，事务提交后清除缓存。再点一次查询，检查是否读到新库存。");
  }
  async function probe() {
    wait(true);
    try {
      const res = await fetch("/v1/products", {
        signal: AbortSignal.timeout(10000),
        headers: {
          "X-Shop-User":
            localStorage.getItem("shiwu-user") === "bob" ? "bob" : "alice",
        },
      });
      if (!res.ok) throw Error();
      const rows = await res.json();
      setActual(
        (res.headers.get("X-Catalog-Source") || "未知来源") +
          " · 实际手册库存 " +
          rows.find((x: { sku: string }) => x.sku === "GO-BOOK").stock +
          " 件",
      );
    } catch {
      setActual("读取失败，请检查本地 API。");
    } finally {
      wait(false);
    }
  }
  return (
    <article className="lesson">
      <h2>缓存实验 · 为什么下单后要清缓存？</h2>
      <p>
        Cache Aside
        先查缓存，没找到再查数据库。下单时数据库决定能否扣减。下面模拟一组商品，不会修改你的购物车。
      </p>
      <div className="trace">
        <div>
          <small>数据库库存</small>
          {stock} 件
        </div>
        <div>
          <small>Redis 快照</small>
          {offline ? "离线" : cached === null ? "空" : cached + " 件"}
        </div>
        <div>
          <small>列表回源查询</small>
          {reads} 次
        </div>
      </div>
      <p aria-live="polite">{note}</p>
      <div className="tabs">
        <button className="chosen" onClick={read}>
          查询库存
        </button>
        <button onClick={buy} disabled={stock === 0}>
          购买 1 件
        </button>
        <button
          onClick={() => {
            toggle(!offline);
            show(
              offline
                ? "模拟 Redis 恢复。若停机时漏掉失效，点查询观察旧快照，再让它过期。"
                : "已模拟 Redis 停机，可以继续读库存或下单。",
            );
          }}
        >
          {offline ? "恢复 Redis" : "停用 Redis"}
        </button>
        <button
          disabled={offline || cached === null}
          onClick={() => {
            setCached(null);
            show("快照已过期，下一次查询会回源。");
          }}
        >
          模拟过期
        </button>
        <button
          onClick={() => {
            setCached(null);
            setReads(0);
            setStock(10);
            toggle(false);
            show("已重置模拟库存。");
          }}
        >
          重置
        </button>
      </div>
      <p>
        常见错误是把缓存里的库存当成成交保证。试着先查询，再停用
        Redis、购买、恢复和查询。库存差异会在快照过期后消失。
      </p>
      <pre>
        {
          "// 事务成功后再失效，失败或重试不重复扣减。\nif created && s.Invalidate != nil {\n    s.Invalidate(ctx)\n}"
        }
      </pre>
      {local && (
        <div className="row">
          <button className="secondary" disabled={waiting} onClick={probe}>
            读取本机接口
          </button>
          <span role="status">{actual}</span>
        </div>
      )}
      <div className="links">
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/cache.md">
          本地实验 · make cache-test ↗
        </a>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/internal/infrastructure/catalog/cache.go">
          查看缓存源码 ↗
        </a>
      </div>
    </article>
  );
}
