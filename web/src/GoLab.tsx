import { useState } from "react";
import { lessons } from "./goLessons.mjs";

declare const __GO_EXAMPLES__: Record<string, { code: string; answer: string }>;
const storageKey = "shiwu-go-exercises-v1";
const href = (i: number) => "#go-core?topic=" + lessons[i].id;

function completed(): string[] {
  try {
    const ids = JSON.parse(localStorage.getItem(storageKey) ?? "[]");
    return lessons
      .filter((l) => Array.isArray(ids) && ids.includes(l.id))
      .map((l) => l.id);
  } catch {
    return [];
  }
}

export function GoLab({ topic }: { topic: string | null }) {
  const index = Math.max(
    0,
    lessons.findIndex((l) => l.id === topic),
  );
  const [done, save] = useState(completed);
  const [persistent, remember] = useState(true);
  function mark(id: string) {
    if (done.includes(id)) return;
    const next = [...done, id];
    save(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
    } catch {
      remember(false);
    }
  }
  return (
    <section className="learn waves go-lab">
      <div className="row">
        <a href="#learn">← 学习地图</a>
        <a href="#diagnostics">订单性能诊断 →</a>
      </div>
      <h1>Go 核心实训</h1>
      <p>
        从一份购物车出发，读代码、推演执行顺序，再猜输出。答对后在本机记录进度。
      </p>
      <div className="row">
        <b>
          已答对 {done.length} / {lessons.length}
        </b>
        <progress
          aria-label="答题进度"
          value={done.length}
          max={lessons.length}
        />
      </div>
      {!persistent && (
        <p role="status">浏览器无法保存，本次进度只在当前页面有效。</p>
      )}
      <div className="go-grid">
        {lessons.map((l, i) => (
          <a
            key={l.id}
            href={href(i)}
            aria-current={index === i ? "step" : undefined}
          >
            <small>
              {done.includes(l.id) ? "✓" : String(i + 1).padStart(2, "0")}
            </small>
            {l.title}
          </a>
        ))}
      </div>
      <Exercise key={index} index={index} mark={mark} />
    </section>
  );
}

function Exercise({
  index,
  mark,
}: {
  index: number;
  mark: (id: string) => void;
}) {
  const lesson = lessons[index];
  const [step, move] = useState(0);
  const [choice, choose] = useState("");
  const { code, answer } = __GO_EXAMPLES__[lesson.id];
  const answers = [lesson.wrong, answer];
  if ([0, 3, 4, 6, 9, 11].includes(index)) answers.reverse();
  return (
    <article className="wave-board">
      <h2>{lesson.heading}</h2>
      <p>{lesson.concept}</p>
      <div className="go-trace">
        {lesson.steps.map(([title], i) => (
          <button
            key={title}
            aria-label={String(i + 1) + " · " + title}
            aria-pressed={step === i}
            onClick={() => move(i)}
          >
            {i + 1} · {title}
          </button>
        ))}
      </div>
      <p className="go-detail" aria-live="polite">
        {lesson.steps[step][1]}
      </p>
      <b>下面的 Go 代码会输出什么？</b>
      <pre>
        <code>{code}</code>
      </pre>
      <div className="go-answers">
        {answers.map((a) => (
          <button
            key={a}
            aria-pressed={choice === a}
            onClick={() => {
              choose(a);
              if (a === answer) mark(lesson.id);
            }}
          >
            {a}
          </button>
        ))}
      </div>
      <div role="status">
        {choice && (
          <p>
            {choice === answer ? "答对了。" : "再试一次。"}
            {choice === answer ? lesson.steps[2][1] : lesson.pitfall}
          </p>
        )}
      </div>
      <details>
        <summary>本机运行与常见错误</summary>
        <p>
          上方代码取自 Go
          自动测试。页面仅演示流程，运行以下命令可在项目根目录核对输出。
        </p>
        <pre>
          go test -count=1 -v -run '^Example_{lesson.id}$' ./internal/golab
        </pre>
        <p>容易出错的地方　{lesson.pitfall}</p>
      </details>
      <p>
        <strong>回到项目　</strong>
        {lesson.use}
      </p>
      <div className="row">
        <a
          target="_blank"
          rel="noreferrer"
          href={
            "https://github.com/wohaidingdezhu/order-service/blob/main/" +
            lesson.path
          }
        >
          读项目源码 ↗
        </a>
        {index + 1 < lessons.length ? (
          <a href={href(index + 1)}>下一题 · {lessons[index + 1].title} →</a>
        ) : (
          <a href="#diagnostics">看 60 秒压测 →</a>
        )}
      </div>
    </article>
  );
}
