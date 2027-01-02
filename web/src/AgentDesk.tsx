import { useEffect, useRef, useState } from "react";
import { api, demo } from "./store.mjs";
import { readCheckpoint, submitOnce } from "./recovery.mjs";
import {
  ModelReplay,
  ModelUsage,
  UsageSummary,
  type Measurement,
} from "./AgentUsage";
import { AgentStatus } from "./AgentStatus";
import { meta } from "./catalog.mjs";
declare const __LOCAL__: boolean;
const client = __LOCAL__ ? api : demo;
const base = "/agent/runs";
const phases = {
  running: "分析中",
  review: "待你审批",
  done: "已执行",
  rejected: "已拒绝",
  stopped: "已终止",
  stale: "方案失效",
};
const tools: Record<string, string> = {
  inspect_order: "核对订单",
  count_items: "清点商品",
  read_cancel_rule: "查询取消规则",
  read_return_rule: "查询退货规则",
  cancel: "取消订单",
  return: "申请整单退货",
  stop: "终止任务",
  reject: "拒绝方案",
  recheck: "重新核验",
};
type Order = {
  id: number;
  status: string;
  total_cents: number;
  items: { sku: string; quantity: number }[];
  expires_at: string;
};
type Run = {
  id: number;
  phase: keyof typeof phases;
  order: Order;
  steps: {
    tool: string;
    result: string;
    source: string;
    inference?: Measurement;
    options?: string[];
  }[];
  updated_at: string;
};
const amount = (o: Order) => "¥" + (o.total_cents / 100).toFixed(2);
const active = (r: Run) => r.phase === "running" || r.phase === "review";
const summary = (o: Order) =>
  o.items
    .map((x) => (meta[x.sku]?.name ?? x.sku) + " × " + x.quantity)
    .join("、");

export function AgentDesk({ user, params }: { user: string; params: string }) {
  const orderID = Number(new URLSearchParams(params).get("order"));
  const [runs, setRuns] = useState<Run[]>([]);
  const [orders, setOrders] = useState<Order[]>([]);
  const [selected, pick] = useState(0);
  const [busy, working] = useState("刷新");
  const [error, fail] = useState("");
  const [dropFor, simulate] = useState<number | null>(null);
  const [checks, setChecks] = useState<
    Record<number, { blocked: boolean; message: string }>
  >({});
  const check = checks[selected];
  const pause = useRef(false);
  // 终止操作可以抢在慢步骤返回前发出。旧操作只能结束自己的请求，不能覆盖较新的界面状态。
  const operation = useRef(0);
  const alive = useRef(true);
  const confirm = useRef<HTMLDialogElement>(null);
  const current = runs.find((r) => r.id === selected);
  const cancel = current?.order.status === "pending";
  const action = cancel ? "取消订单" : "申请整单退货";
  const consequence = cancel
    ? "取消后立即释放整单库存，无法继续付款。"
    : "提交后进入退货中，仍需客服确认退款。";
  const phase = (r: Run) =>
    r.phase === "running" && !busy ? "可继续" : phases[r.phase];
  // 所有步骤单独请求。刷新只读取保存的状态，绝不替买家点击批准。
  async function refresh(keep?: Run) {
    const [list, pending, completed] = await Promise.all([
      client(user, base, null, ""),
      ...["pending", "completed"].map((status) =>
        client(user, "/orders", { limit: 10, status }, ""),
      ),
    ]);
    if (!alive.current) return;
    const rows: Run[] = list;
    // 终态可能被其他标签页新建的任务挤出历史列表。仍保留刚核对过的那一条。
    if (keep && !rows.some((r) => r.id === keep.id)) rows.unshift(keep);
    if (!keep) {
      setChecks({});
      simulate(null);
    }
    setRuns(rows);
    setOrders(
      [...pending.items, ...completed.items].filter(
        (o) => !rows.some((r) => active(r) && r.order.id === o.id),
      ),
    );
    pick(
      (prev) =>
        rows.find((r) => r.id === prev)?.id ??
        (orderID
          ? (rows.find((r) => r.order.id === orderID && active(r))?.id ??
            rows.find((r) => r.order.id === orderID)?.id)
          : (rows.find(active)?.id ?? rows[0]?.id)) ??
        0,
    );
  }
  async function perform(label: string, fn: (ticket: number) => Promise<void>) {
    const ticket = ++operation.current;
    fail("");
    working(label);
    pause.current = false;
    try {
      await fn(ticket);
    } catch (e) {
      if (alive.current && ticket === operation.current)
        fail(
          (e instanceof Error ? e.message : "请求失败") +
            "。请刷新任务核对最近一次保存的步骤。",
        );
    } finally {
      if (alive.current && ticket === operation.current) working("");
    }
  }
  useEffect(() => {
    alive.current = true;
    void perform("刷新", () => refresh());
    return () => {
      alive.current = false;
      pause.current = true;
    };
  }, []);
  function save(r: Run) {
    pick(r.id);
    setRuns((old) => [r, ...old.filter((x) => x.id !== r.id)]);
    if (active(r)) setOrders((old) => old.filter((o) => o.id !== r.order.id));
  }
  function start(id: number) {
    void perform("创建", async () => {
      save(await client(user, base, { order_id: id }, ""));
    });
  }
  const read = (id: number) => client(user, base + "/" + id, null, "");
  function report(id: number, message: string, blocked = false) {
    setChecks((old) => ({ ...old, [id]: { message, blocked } }));
  }
  function verify(before: Run) {
    void perform("核对", async (ticket) => {
      const saved = await readCheckpoint(before, read);
      if (!alive.current || ticket !== operation.current) return;
      save(saved);
      report(
        saved.id,
        `已重新核对检查点 ${saved.steps.length}。请按当前进度决定下一步。`,
      );
      if (!active(saved)) await refresh(saved);
    });
  }
  function run(cmd: string) {
    const interrupt = cmd === "stop" && ["auto", "step", "暂停"].includes(busy);
    if (!current || check?.blocked || (busy && !interrupt)) return;
    const first = current;
    void perform(cmd, async (ticket) => {
      let r = first;
      const auto = cmd === "auto";
      const valid = () => alive.current && ticket === operation.current;
      let drop = !__LOCAL__ && dropFor === first.id;
      simulate(null);
      report(first.id, "");
      do {
        // 等待回读时，用户可能已终止任务。旧操作不得写入新操作的提示或检查点。
        let outcome;
        try {
          outcome = await submitOnce(
            r,
            () =>
              client(
                user,
                base + "/" + r.id + "/" + (auto ? "step" : cmd),
                { version: r.steps.length },
                "",
              ),
            read,
            valid,
            drop,
          );
        } catch {
          if (valid())
            report(
              r.id,
              "暂时无法核对提交结果。请恢复网络后重新核对，系统不会自动重发。",
              true,
            );
          return;
        }
        if (!outcome || !valid()) return;
        const previous = r.steps.length;
        r = outcome.run;
        save(r);
        if (outcome.recovered) {
          const unchanged = r.steps.length === previous;
          report(
            r.id,
            unchanged
              ? `暂未看到新检查点，操作可能仍在处理。请稍后重新核对。未自动重发。 ${outcome.reason}`
              : `已回读检查点 ${r.steps.length} · ${r.phase === "running" ? "可继续" : phases[r.phase]}。未重发操作。${auto ? "自动推进已暂停。" : ""}`,
            unchanged,
          );
          break;
        }
        drop = false;
        if (!auto || r.phase !== "running") break;
        // 给用户一个在两步之间暂停的机会。已在处理的单步允许完成并保存。
        await new Promise((resolve) =>
          setTimeout(resolve, __LOCAL__ ? 350 : 800),
        );
      } while (
        !pause.current &&
        alive.current &&
        ticket === operation.current &&
        r.steps.length < 3
      );
      if (alive.current && ticket === operation.current && !active(r))
        await refresh(r);
    });
  }
  return (
    <section className="learn agent-desk">
      <div className="row">
        <a href="#orders">← 我的订单</a>
        <a href="#traces">请求追踪实验室</a>
        <a href="#concurrency">高并发实验室</a>
        <a href="#assistant">问订单助手 →</a>
      </div>
      <div className="run-title">
        <div>
          <small>{__LOCAL__ ? "本机商店" : "浏览器模拟 · 仅本机保存"}</small>
          <h1>Agent 任务</h1>
        </div>
        <button
          className="secondary"
          disabled={!!busy}
          onClick={() => perform("刷新", () => refresh())}
        >
          刷新任务
        </button>
      </div>
      <p>
        选择待支付或已完成的订单。Agent
        会核对订单、商品和规则，等你批准后才能取消订单或申请退货。
      </p>
      {__LOCAL__ ? (
        <AgentStatus user={user} />
      ) : (
        <>
          <ModelReplay tools={tools} />
          <details className="agent-start">
            <summary>如何在本机启动真实 Agent</summary>
            <p>
              准备 Go、Docker Compose、Python 3 和 Node.js，在订单项目根目录运行{" "}
              <code>make shop</code>。首次启动会下载模型。
            </p>
            <p>
              打开 <code>http://127.0.0.1:5177/#agent</code>，先检查
              Go、数据库和 Qwen。提交演示订单后，点「交给 Agent 分析」。
            </p>
            <p>
              后台商店把订单和 Agent 检查点保存在 PostgreSQL
              独立数据卷中。重建容器后可从上一步继续，等待审批的任务仍需手动确认。此公开页面只在浏览器保存模拟数据。
            </p>
          </details>
        </>
      )}
      <details className="agent-start">
        <summary>重启后怎样找回任务？</summary>
        <p>
          {__LOCAL__
            ? "进入原买家账号，刷新任务，按任务号核对检查点。未完成的任务全部列出，历史列表显示最近十条。"
            : "演示进度只保存在当前浏览器。切回原演示账号并刷新页面即可查看，清除站点数据会删除模拟进度。"}
        </p>
        <p>
          已保存的工具结果会保留。分析中的任务需手动继续，待审批的任务不会自动执行。订单过期时，系统会重新核对并阻止过时的操作。
        </p>
        <p>
          本机后台商店可用 <code>make shop-backup</code> 导出备份，用{" "}
          <code>make shop-verify</code> 在隔离库试恢复。需要加密时，首次运行{" "}
          <code>make shop-vault-init</code>，再用{" "}
          <code>make shop-vault-backup</code> 备份并验证。默认只保存在本机。
          <a
            href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/persistence.md"
            target="_blank"
            rel="noreferrer"
          >
            {" "}
            查看存储与恢复实验 ↗
          </a>
        </p>
      </details>
      {error && <p role="alert">{error}</p>}
      <div className="run-grid">
        <aside>
          <h2>选择订单</h2>
          {orders.map((o) => (
            <button
              key={o.id}
              disabled={!!busy}
              onClick={() => start(o.id)}
              className={o.id === orderID ? "focus-order" : ""}
            >
              <b>
                #{o.id} · {o.status === "pending" ? "待支付" : "已完成"} ·{" "}
                {amount(o)}
              </b>
              <span>{summary(o)}</span>
              <em>创建任务 →</em>
            </button>
          ))}
          {orderID > 0 &&
            !orders.some((o) => o.id === orderID) &&
            !runs.some((r) => r.order.id === orderID) &&
            !busy && (
              <button onClick={() => start(orderID)}>
                为订单 #{orderID} 创建任务
              </button>
            )}
          {!orders.length && !busy && (
            <p>
              {runs.some(active) ? "已有任务可以继续。" : "暂无可分析的订单。"}{" "}
              <a href="#shop">去选购</a>
            </p>
          )}
          {!__LOCAL__ && !orders.length && !runs.some(active) && (
            <button
              className="focus-order"
              disabled={!!busy}
              onClick={() =>
                perform("创建", async () => {
                  const o = await demo(
                    user,
                    "/place",
                    { items: [{ sku: "GO-MUG", quantity: 1 }], coupon: "" },
                    crypto.randomUUID(),
                  );
                  save(await demo(user, base, { order_id: o.id }, ""));
                })
              }
            >
              <b>创建咖啡杯演示订单</b>
              <span>仅在此浏览器预扣 1 件，无需真实付款</span>
            </button>
          )}
          {runs.length > 0 && (
            <>
              <h2>我的任务</h2>
              {runs.map((r) => (
                <button
                  key={r.id}
                  disabled={!!busy}
                  aria-pressed={selected === r.id}
                  onClick={() => {
                    simulate(null);
                    pick(r.id);
                  }}
                >
                  <b>
                    订单 #{r.order.id} · {phase(r)}
                  </b>
                  <span>
                    任务 {r.id} ·{" "}
                    {new Date(r.updated_at).toLocaleString("zh-CN")}
                  </span>
                </button>
              ))}
            </>
          )}
        </aside>
        <article className="run-panel" aria-live="polite">
          {!current ? (
            <>
              <h2>{busy ? "正在读取任务…" : "从一笔订单开始"}</h2>
              <ol>
                {[
                  "创建任务，保存订单快照",
                  "运行工具，每一步单独保存",
                  "核对影响，批准或拒绝",
                ].map((text) => (
                  <li key={text}>{text}</li>
                ))}
              </ol>
              <p>
                可单步执行并刷新页面，观察任务从上次保存的位置继续。关闭页面会暂停自动推进。
              </p>
            </>
          ) : (
            <>
              <div className="row">
                <h2>
                  订单 #{current.order.id} · {amount(current.order)}
                </h2>
                <b className="agent-mode">{phase(current)}</b>
              </div>
              <p>{summary(current.order)}</p>
              <div className="run-track">
                {["工具分析", "人工审批", "结束"].map((s, i) => (
                  <span
                    key={s}
                    className={
                      i ===
                      (current.phase === "running"
                        ? 0
                        : current.phase === "review"
                          ? 1
                          : 2)
                        ? "here"
                        : ""
                    }
                  >
                    {s}
                  </span>
                ))}
              </div>
              {__LOCAL__ && <UsageSummary steps={current.steps} />}
              <ol>
                {current.steps.map((s, i) => (
                  <li key={i}>
                    <b>{tools[s.tool]}</b>
                    <small>{s.source}</small>
                    <code>{s.tool}</code>
                    <p>{s.result}</p>
                    {__LOCAL__ && s.inference && (
                      <ModelUsage value={s.inference} />
                    )}
                    {s.options && (
                      <details className="step-info">
                        <summary>查看工具选择与检查点</summary>
                        <p>
                          可用工具 · {s.options.map((k) => tools[k]).join("、")}
                          <br />
                          {s.source === "本机 Qwen"
                            ? "模型从候选中选出此工具，服务端再次校验。"
                            : s.source === "模型忙 · 规则回退"
                              ? "另一项任务正在使用模型，本步按规则选择，审批要求不变。"
                              : s.source === "规则回退"
                                ? "模型不可用或选择无效，改用首个合规工具。"
                                : s.options.length === 1
                                  ? "仅剩一项，直接执行。"
                                  : "按预设顺序选择首个可用工具。"}
                          <br />
                          检查点 {i + 1} · 继续时跳过已保存步骤。
                        </p>
                      </details>
                    )}
                  </li>
                ))}
              </ol>
              {check?.message && (
                <div className="run-result" role="status">
                  <p>{check.message}</p>
                  {check.blocked && (
                    <button
                      className="secondary"
                      disabled={!!busy}
                      onClick={() => verify(current)}
                    >
                      重新核对结果
                    </button>
                  )}
                </div>
              )}
              {!__LOCAL__ && active(current) && !check?.blocked && (
                <div className="run-drill">
                  <label>
                    <input
                      type="checkbox"
                      checked={dropFor === current.id}
                      disabled={!!busy}
                      onChange={(e) =>
                        simulate(e.target.checked ? current.id : null)
                      }
                    />{" "}
                    模拟下次响应丢失
                  </label>
                  <small>本机保存后丢弃返回值，观察页面如何找回进度。</small>
                </div>
              )}
              {!check?.blocked && current.phase === "running" && (
                <>
                  <p>
                    已保存 {current.steps.length} / 3 步 ·{" "}
                    {busy === "auto" ? "正在选择工具" : "接下来只会读取资料"}
                  </p>
                  <div className="run-actions">
                    {busy === "auto" ? (
                      <button
                        className="secondary"
                        onClick={() => {
                          pause.current = true;
                          working("暂停");
                        }}
                      >
                        暂停运行
                      </button>
                    ) : (
                      <>
                        <button
                          className="primary"
                          disabled={!!busy}
                          onClick={() => run("auto")}
                        >
                          {current.steps.length ? "继续运行" : "运行到审批"}
                        </button>
                        <button
                          className="secondary"
                          disabled={!!busy}
                          onClick={() => run("step")}
                        >
                          单步执行
                        </button>
                      </>
                    )}
                    <button
                      disabled={
                        !!busy && !["auto", "step", "暂停"].includes(busy)
                      }
                      onClick={() => run("stop")}
                    >
                      {busy === "stop" ? "正在终止" : "终止任务"}
                    </button>
                  </div>
                  <p>暂停会保留进度。终止会结束本次任务，不会取消订单。</p>
                </>
              )}
              {!check?.blocked && current.phase === "review" && (
                <div className="run-review">
                  <b>请审批 · {action}</b>
                  <p>{consequence}</p>
                  <div className="run-actions">
                    <button
                      className="primary"
                      disabled={!!busy}
                      onClick={() => confirm.current?.showModal()}
                    >
                      核对并批准
                    </button>
                    <button
                      className="secondary"
                      disabled={!!busy}
                      onClick={() => run("reject")}
                    >
                      拒绝方案
                    </button>
                  </div>
                  <dialog ref={confirm} aria-label="确认审批">
                    <h2>确认{action}？</h2>
                    <p>
                      订单 #{current.order.id} · {amount(current.order)}
                      <br />
                      {summary(current.order)}
                    </p>
                    <p>{consequence}</p>
                    <button
                      className="secondary"
                      onClick={() => confirm.current?.close()}
                    >
                      返回核对
                    </button>
                    <button
                      className="primary"
                      onClick={() => {
                        confirm.current?.close();
                        run("approve");
                      }}
                    >
                      批准并{action}
                    </button>
                  </dialog>
                </div>
              )}
              {!active(current) && <a href="#orders">返回我的订单 →</a>}
            </>
          )}
          <p>
            <a
              href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/agent.md"
              target="_blank"
              rel="noreferrer"
            >
              学习工具选择与断点恢复 ↗
            </a>
          </p>
        </article>
      </div>
    </section>
  );
}
