import { useState } from "react";
import example from "./agent-sample.json";

export type Measurement = {
  duration_ms: number;
  usage?: { input: number; output: number };
};
type Step = { inference?: Measurement };

export function ModelUsage({ value }: { value: Measurement }) {
  return (
    <span className="model-usage">
      请求 {value.duration_ms} ms ·{" "}
      {value.usage
        ? `输入 ${value.usage.input} / 输出 ${value.usage.output} Token`
        : "模型未返回完整用量"}
    </span>
  );
}

// 从已保存的检查点重新计算。重复回读同一个版本不会增加次数，规则执行也没有推理耗时。
export function UsageSummary({ steps }: { steps: Step[] }) {
  const calls = steps.flatMap((s) => (s.inference ? [s.inference] : []));
  if (!calls.length) return null;
  const total = calls.reduce((sum, m) => sum + m.duration_ms, 0);
  const counted = calls.every((m) => m.usage);
  const tokens = calls.reduce(
    (sum, m) => sum + (m.usage?.input ?? 0) + (m.usage?.output ?? 0),
    0,
  );
  return (
    <div className="usage-summary">
      <span>
        模型请求 <b>{calls.length} 次</b>
      </span>
      <span>
        累计耗时 <b>{total} ms</b>
      </span>
      <span>
        总用量 <b>{counted ? tokens + " Token" : "数据不全"}</b>
      </span>
    </div>
  );
}

// Pages 只回放脱敏实测值，不向当前任务写入推理用量。
export function ModelReplay({ tools }: { tools: Record<string, string> }) {
  const [index, select] = useState(0);
  const step = example[index];
  return (
    <details className="model-replay">
      <summary>查看 Qwen 实测回放</summary>
      <p>
        本机 Qwen2.5 0.5B ·
        历史样本。当前页面使用浏览器规则，切换步骤不会调用模型。
      </p>
      <UsageSummary steps={example} />
      <div className="replay-track" role="group" aria-label="实测步骤">
        {example.map((s, i) => (
          <button
            key={s.tool}
            aria-pressed={i === index}
            onClick={() => select(i)}
          >
            <small>
              0{i + 1} · {s.inference ? "模型选择" : "规则执行"}
            </small>
            <b>{tools[s.tool]}</b>
          </button>
        ))}
      </div>
      <div className="replay-detail" aria-live="polite">
        <b>候选工具</b>
        <div className="replay-options">
          {step.options.map((k) => (
            <span className={step.tool === k ? "chosen" : ""} key={k}>
              {tools[k]}
              {step.tool === k ? " ✓" : ""}
            </span>
          ))}
        </div>
        <p>
          执行 <code>{step.tool}</code>
        </p>
        {step.inference ? (
          <ModelUsage value={step.inference} />
        ) : (
          <p>只剩一个可用工具，Go 直接执行，省去一次推理。</p>
        )}
        <p>
          {index === 0
            ? "16 个请求同时推进第一步。只有一个请求调用模型并保存结果，其余 15 个收到版本冲突。"
            : index === 1
              ? "重建服务后读取检查点，跳过已完成的检查。"
              : "三项检查完成后停在人工审批，模型不能自行取消订单。"}
        </p>
      </div>
      <p>
        Token
        是模型处理文本的计量单位。耗时包含请求往返和输出校验，不含工具执行、写库与人工等待。
      </p>
    </details>
  );
}
