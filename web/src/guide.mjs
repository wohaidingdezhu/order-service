import { documentMatch } from "./search.mjs";
import { catalog } from "./catalog.mjs";

// 只把问题转换成已注册的查询，不能由文本注入账号、地址或任意工具名称。
const aliases = {
  "GO-MUG": "杯子",
  "GO-BOOK": "手册",
  AUDIO: "耳机",
  CLOCK: "闹钟",
  NOTE: "手账",
  LAMP: "台灯",
  KEYS: "键盘",
  BAG: "帆布袋",
};
export function interpret(raw, context = {}) {
  const question = raw.trim();
  if (!question || [...question].length > 120)
    throw Error("请输入 1 到 120 个字。");
  if (
    /(帮我|替我|给我|直接|执行|立即|现在|马上)(去)?(付[款钱]|支付|下单|退款|发货|收货|取消)/.test(
      question,
    ) ||
    /^(付款|支付|下单|发货)[！!。]?$/.test(question)
  )
    return { intent: "pay" };
  if (
    context.topic &&
    /^(能否|能不能|能|请|再)?(具体点|举个例子|举例|具体怎么做|然后呢|详细说说|怎么操作|举例说明)(吗)?[？?。！!]*$/.test(
      question,
    )
  )
    return { intent: "guide", topic: context.topic };
  const matches = catalog.filter(
    (p) =>
      question.includes(p.name) ||
      (aliases[p.sku] && question.includes(aliases[p.sku])) ||
      question.toUpperCase().includes(p.sku),
  );
  const pending = /待付|待支付|还要付|没付的订单|要付多少钱|还有几笔/.test(
    question,
  );
  const stock = /库存|还有几(?!笔)|剩多少|有货|还剩|多少件|几只/.test(question);
  if (
    /页面显示|显示有货|多久|过期|期限|取消|预扣|扣库存|回补库存|释放库存|退货|退款|优惠|满减|积分|不一致|不准|缓存|超时|发货|售后|权限/.test(
      question,
    )
  )
    return { intent: "guide", question };
  if (matches.length > 1) throw Error("一次查一件商品，请先选一个商品名。");
  const sku = matches[0] ? String(matches[0].sku) : context.sku;
  if (stock || (matches.length && /呢[？?]?$/.test(question))) {
    if (!sku) throw Error("想查哪件商品？试试“咖啡杯还有几只”。");
    if (
      !matches.length &&
      !/^(那)?(它|这[个件款商品]+|现在|还有|还剩|库存|查库存|有货|剩多少)/.test(
        question,
      )
    )
      return { intent: "guide", question };
    return { intent: pending ? "overview" : "stock", sku: String(sku) };
  }
  if (pending) return { intent: "pending" };
  return { intent: "guide", question };
}

export function lookup(topics, question) {
  const text = question.toLowerCase();
  return topics
    .map((t) => ({
      topic: t,
      score: t.terms.filter((word) => text.includes(word)).length,
    }))
    .filter((v) => v.score > 0)
    .sort((a, b) => b.score - a.score)[0]?.topic;
}

export function guideEvents(topics, { topic, question }) {
  let match = topic
    ? topics.find((t) => t.id === topic)
    : /登录.*过期|过期.*登录/.test(question)
      ? topics.find((t) => t.id === "permission")
      : lookup(topics, question);
  let trace;
  if (!match && !topic) {
    ({ match, trace } = documentMatch(topics, question));
  }
  return [
    { kind: "tool", text: "searchGuide(商店规则)" },
    match
      ? {
          kind: "result",
          text: topic ? match.example : match.answer,
          trace,
          source: topic
            ? "上轮主题 · 示例"
            : trace
              ? "文档检索 · BM25"
              : "关键词检索",
          topic: match.id,
        }
      : {
          kind: "result",
          text: "商店资料里没有找到依据。可以问满减券、支付期限、收货积分或退货流程。",
          trace,
          source: "未命中",
        },
    { kind: "done", text: "查询完成" },
  ];
}
