import { useState } from "react";

// 对照 Go 端的 Actor.Allows。练习只改变三个输入，不会发起写请求。
export function AccessLab() {
  const [role, pick] = useState("买家"),
    [action, choose] = useState("发货"),
    [valid, toggle] = useState(true);
  const allowed = (action === "发货" ? "商户" : "客服") === role;
  const result = !valid
    ? "401 · 先刷新令牌"
    : !allowed
      ? "403 · 权限不足"
      : "200 · 允许处理";
  return (
    <article className="lesson">
      <h2>权限实验 · 谁能给订单发货？</h2>
      <p>
        认证回答“你是谁”，授权回答“你能做什么”。这里假设订单已经满足操作条件。先选身份和动作，再让访问令牌过期，观察哪一步会拦住请求。
      </p>
      <div className="tabs" aria-label="模拟身份">
        {["买家", "商户", "客服"].map((r) => (
          <button
            key={r}
            aria-pressed={role === r}
            className={role === r ? "chosen" : ""}
            onClick={() => pick(r)}
          >
            {r}
          </button>
        ))}
      </div>
      <div className="tabs" aria-label="模拟操作">
        {["发货", "退款"].map((a) => (
          <button
            key={a}
            aria-pressed={action === a}
            className={action === a ? "chosen" : ""}
            onClick={() => choose(a)}
          >
            {a}
          </button>
        ))}
        <button onClick={() => toggle(!valid)}>
          {valid ? "模拟令牌过期" : "刷新令牌"}
        </button>
      </div>
      <div className="trace" aria-live="polite">
        <div>
          <small>认证</small>
          {valid ? role : "令牌过期"}
        </div>
        <div>
          <small>角色授权</small>
          {valid ? role + "申请" + action : "尚未执行"}
        </div>
        <div>
          <small>模拟响应</small>
          {result}
        </div>
      </div>
      <pre>
        {
          "// 先验证权限，再查询并锁定订单。\nif !actor.Allows(action) {\n    return entity.Checkout{}, entity.ErrForbidden\n}"
        }
      </pre>
      <p>
        常见错误是只隐藏按钮。试着用买家身份刷新令牌，仍然不能发货。运行{" "}
        <code>go test -race ./internal/session</code>
        ，验证同一枚刷新令牌只有一次能成功。
      </p>
      <div className="links">
        <a href="#merchant">进入工作台 →</a>
        <a href="https://github.com/wohaidingdezhu/order-service/blob/main/docs/access.md">
          查看调用链与实测步骤 ↗
        </a>
      </div>
    </article>
  );
}
