import { useState } from "react";
const steps = [
  [
    "变量定义",
    "先给一个值起个名字。stock 是整数，表示货架上还能买多少件。",
    "// 用 := 声明并初始化变量\nstock := 10\nquantity := 2\nstock -= quantity\nfmt.Println(stock)",
    "同一作用域用 := 重复声明同一个变量会编译失败。给已有变量赋值用 =。",
    "entity/order.go",
  ],
  [
    "中间件",
    "浏览器带着请求访问接口。中间件先核验身份，再把用户标识交给下一步。",
    '// 从已经通过认证的上下文获取用户\nowner := c.GetString("owner")',
    "不能直接把请求体中的用户名当作已登录身份。",
    "controller/restapi/v1/router.go",
  ],
  [
    "Controller",
    "把 HTTP 中的 JSON 读成 Go 结构体，先检查格式，再把值传给业务层。",
    "// 请求体转换为购物车\nvar b entity.Basket\nerr := d.Decode(&b)",
    "只允许客户端指定商品编号、数量和优惠券，不接受客户端填写的价格。",
    "controller/restapi/v2/router.go",
  ],
  [
    "UseCase",
    "校验数量、重复 SKU 和优惠券。把商品按固定顺序排列，减少两个事务反向等待的机会。",
    "// 按商品编号排好顺序，再交给仓储\nslices.SortFunc(b.Items, func(a,b entity.Line) int {\n  return strings.Compare(a.SKU,b.SKU)\n})",
    "只在页面禁用按钮无法阻止重复请求，后端也要校验。",
    "usecase/checkout/checkout.go",
  ],
  [
    "Domain",
    "状态机定义订单可以从哪个状态走到哪个状态，例如待支付才允许取消。",
    "// 先检查当前状态和支付期限\nnext, err := o.Next(action, due)",
    "重复支付回调不应让已发货订单退回待发货。这个规则在支付阶段执行。",
    "entity/checkout.go",
  ],
  [
    "Repository",
    "在同一个事务中锁商品、计算金额、写入订单并扣库存。任何一行失败，前面已写的行会一起回滚。",
    "// 只有剩余库存足够，更新才能成功\nUPDATE products SET stock=stock+$1\nWHERE sku=$2 AND stock+$1>=0",
    "先读库存再在应用中无条件写回，会让两个请求买到同一件。",
    "repo/persistent/checkout/checkout.go",
  ],
  [
    "PostgreSQL",
    "事务提交后，其他请求才能看到这张订单。库存流水记录数量变化，Outbox 记录待发送的事件。",
    "-- 查看已写入但未发送的事件\nSELECT event_id, status FROM order_outbox\nWHERE sent_at IS NULL ORDER BY event_id;",
    "写入事件不代表消费者已收到。消息转发和消费幂等是后续练习。",
    "repo/persistent/checkout/checkout.go",
  ],
];
export function Learn({
  products,
  orders,
}: {
  products: { name: string; stock: number }[];
  orders: { status: string }[];
}) {
  const [step, go] = useState(0),
    [qty, set] = useState(2),
    [tool, run] = useState("");
  const [title, desc, code, err, path] = steps[step];
  const info = products.find((p) => p.name === tool);
  return (
    <section className="learn">
      <h1>从变量到一笔订单</h1>
      <p>选择步骤查看数据流。支付阶段的状态校验在获取订单锁之后执行。</p>
      <div className="tabs">
        {steps.map(([name], i) => (
          <button
            key={name}
            className={i === step ? "chosen" : ""}
            onClick={() => go(i)}
          >
            {i + 1} · {name}
          </button>
        ))}
      </div>
      <article className="lesson">
        <h2>{title}</h2>
        <p>{desc}</p>
        <pre>{code.replace("quantity := 2", "quantity := " + qty)}</pre>
        {step === 0 && (
          <>
            <label>
              购买 {qty} 件{" "}
              <input
                type="range"
                min="1"
                max="10"
                value={qty}
                onChange={(e) => set(+e.target.value)}
              />
            </label>
            <div className="units">
              {Array.from({ length: 10 }, (_, i) => (
                <i key={i} style={{ opacity: i < 10 - qty ? 1 : 0.16 }} />
              ))}
            </div>
            <strong>
              示例库存 10 − {qty} = {10 - qty} 件
            </strong>
          </>
        )}
        <p>
          <b>常见错误</b>　{err}
        </p>
        <div className="row">
          <a
            href={
              "https://github.com/wohaidingdezhu/order-service/blob/main/internal/" +
              path
            }
          >
            查看项目源码 ↗
          </a>
          <button
            className="primary"
            onClick={() => go((step + 1) % steps.length)}
          >
            {step === steps.length - 1 ? "回到开头" : "下一步 →"}
          </button>
        </div>
      </article>
      <article className="lesson">
        <h2>Agent 实验 · 只读工具</h2>
        <p>
          选择问题，观察工具、输入和结果。这里用固定规则演示工具选择，只读取当前页面数据，未调用大模型。
        </p>
        <div className="tabs">
          <button onClick={() => run("咖啡杯")}>咖啡杯还有几只？</button>
          <button onClick={() => run("orders")}>我有几笔待支付订单？</button>
          <button onClick={() => run("deny")}>替我付款</button>
        </div>
        {tool && (
          <pre>
            {tool === "deny"
              ? "权限检查 → 已拒绝写操作。请在「我的订单」中自行确认。"
              : info
                ? '查询库存 → getStock("GO-MUG") → ' + info.stock + " 件"
                : tool === "orders"
                  ? '当前账号 → countOrders("pending") → ' +
                    orders.filter((o) => o.status === "pending").length +
                    " 笔"
                  : "暂时无法读取库存"}
          </pre>
        )}
      </article>
      <div className="links">
        <a href="https://wohaidingdezhu.github.io/study-go/#/basics/go?at=p01">
          Go 34 集跟学 ↗
        </a>
        <a href="https://wohaidingdezhu.github.io/study-go/#/basics/advanced?at=shop-model">
          文具店 AI 助手 ↗
        </a>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/roadmap.md">
          完整技术路线 ↗
        </a>
      </div>
    </section>
  );
}
