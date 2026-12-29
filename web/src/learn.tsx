import { useState } from "react";
import { AccessLab } from "./AccessLab";
import { CacheLab } from "./CacheLab";
import { DeliveryLab } from "./DeliveryLab";

declare const __LOCAL__: boolean;
const steps = [
  [
    "变量定义",
    "先给一个值起个名字。stock 是整数，表示货架上还能买多少件。",
    "// 用 := 声明并初始化变量\nstock := 10\nquantity := 2\nif quantity > 0 && quantity <= stock {\n  stock -= quantity // 库存足够才扣减\n}\nfmt.Println(stock)",
    "同一作用域用 := 重复声明同一个变量会编译失败。给已有变量赋值用 =。",
    "cmd/stock/main.go",
  ],
  [
    "中间件",
    "浏览器带着请求访问接口。中间件先核验身份，再把用户标识交给下一步。",
    '// 从已经通过认证的上下文获取用户\nactor := c.MustGet("actor").(entity.Actor)',
    "不能直接把请求体中的用户名当作已登录身份。",
    "controller/restapi/v1/session.go",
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
    "-- 只有剩余库存足够，更新才能成功\nUPDATE products SET stock=stock+$1\nWHERE sku=$2 AND stock+$1>=0",
    "先读库存再在应用中无条件写回，会让两个请求买到同一件。",
    "repo/persistent/checkout/checkout.go",
  ],
  [
    "PostgreSQL",
    "事务提交后，其他请求才能看到这张订单。库存流水记录数量变化，Outbox 记录待发送的事件。",
    "-- 查看已写入但未发送的事件\nSELECT event_id, status FROM order_outbox\nWHERE sent_at IS NULL ORDER BY event_id;",
    "写入事件后，本机仍需运行 make worker。看订单记录中的已消费标识来确认积分入账。",
    "repo/persistent/checkout/checkout.go",
  ],
];
// 每步先预测，再执行固定示例。页面不请求写接口，真实测试命令在下方。
const trials = [
  ["把数量改成 11 会怎样？", "go run ./cmd/stock"],
  [
    "去掉 Authorization 会怎样？",
    "go test -v ./internal/controller/restapi/v1 -run TestGuard/anonymous",
  ],
  [
    "请求里多传 price 会怎样？",
    "go test -v ./internal/controller/restapi/v1 -run TestGuard/price",
  ],
  ["两件商品的输入顺序交换会怎样？", "make integration"],
  ["支付后又收到相同支付请求会怎样？", "make stress"],
  ["杯子库存不足，先扣的书怎么办？", "make integration"],
  [
    "整单退款后如何检查流水？",
    "docker compose exec -T db psql -U orders -d orders < docs/reconcile.sql",
  ],
];
const traces = [
  [
    ["有效令牌", "Bearer 凭证", "身份通过", "owner = alice"],
    ["缺少令牌", "无凭证", "拒绝请求", "401 · 不进入业务层"],
  ],
  [
    ["只传商品", "SKU + 数量", "JSON 解码", "得到购物车"],
    ["多传价格", "含 price 字段", "拒绝未知字段", "400 · 未扣库存"],
  ],
  [
    ["杯子在前", "MUG、BOOK", "按 SKU 排序", "先锁 BOOK，再锁 MUG"],
    ["书在前", "BOOK、MUG", "按 SKU 排序", "先锁 BOOK，再锁 MUG"],
  ],
  [
    ["首次支付", "pending", "pay", "paid · 新增 1 个支付事件"],
    ["重复支付", "paid", "pay", "paid · 不再写事件"],
    ["已超时", "pending", "超时后 pay", "expired · 回补库存"],
  ],
  [
    ["库存足够", "书 10、杯 5", "买 1 本书和 2 只杯", "提交 · 书 9、杯 3"],
    ["杯子不足", "书 10、杯 5", "买 1 本书和 9 只杯", "回滚 · 书 10、杯 5"],
  ],
  [
    ["退款完整", "预扣 2 只杯", "退回 2 只", "净变化 0 · 无差异"],
    ["假设少退一只", "预扣 2 只杯", "只退回 1 只", "净变化 −1 · 对账报警"],
  ],
];
function Trace({ step }: { step: number }) {
  const [index, pick] = useState(0);
  const options = traces[step - 1];
  return (
    <>
      <div className="tabs">
        {options.map(([label], i) => (
          <button
            className={index === i ? "chosen" : ""}
            key={label}
            onClick={() => pick(i)}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="trace" aria-live="polite">
        {options[index].slice(1).map((v, i) => (
          <div key={i}>
            <small>{["输入", "处理", "结果"][i]}</small>
            {v}
          </div>
        ))}
      </div>
    </>
  );
}
export function Learn({
  products,
  pending,
}: {
  products: { name: string; stock: number }[];
  pending: number;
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
        <p>
          <strong>先猜一猜　{trials[step][0]}</strong>
        </p>
        <pre>{code.replace("quantity := 2", "quantity := " + qty)}</pre>
        {step === 0 && (
          <>
            <label>
              购买 {qty} 件{" "}
              <input
                type="range"
                min="1"
                max="11"
                value={qty}
                onChange={(e) => set(+e.target.value)}
              />
            </label>
            <div className="units">
              {Array.from({ length: 10 }, (_, i) => (
                <i
                  key={i}
                  style={{ opacity: i < (qty > 10 ? 10 : 10 - qty) ? 1 : 0.16 }}
                />
              ))}
            </div>
            <strong>
              {qty > 10
                ? "库存不足，拒绝购买。仍有 10 件。"
                : "示例库存 10 − " + qty + " = " + (10 - qty) + " 件"}
            </strong>
          </>
        )}
        {step > 0 && <Trace key={step} step={step} />}
        <p>
          本地验证 · 在项目根目录运行{step === 6 ? "（需先启动本机服务）" : ""}
        </p>
        <pre>{trials[step][1]}</pre>
        {step === 0 && (
          <p>
            命令默认购买 2 件。滑块只改变网页示例，想改变终端输出，请修改
            cmd/stock/main.go 的 quantity。
          </p>
        )}
        <p>
          <b>常见错误</b>　{err}
        </p>
        <div className="row">
          <a
            href={
              "https://github.com/wohaidingdezhu/order-service/blob/main/" +
              (step === 0 ? path : "internal/" + path)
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
      <AccessLab />
      <CacheLab local={__LOCAL__} />
      <DeliveryLab />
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
                  ? '当前账号 → countOrders("pending") → ' + pending + " 笔"
                  : "暂时无法读取库存"}
          </pre>
        )}
      </article>
      <div className="links">
        <a href="https://wohaidingdezhu.github.io/study-go/#/basics/go?at=p03">
          第 3 集 · 声明变量与重新赋值 ↗
        </a>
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
