import excerpts from "../../internal/usecase/assistant/excerpts.json" with { type: "json" };

// 与 Go 的分词规则一致。相邻的两个汉字组成一个词，数字和英文保留完整单词。
function tokenize(text) {
  const counts = new Map();
  const add = (w) => counts.set(w, (counts.get(w) ?? 0) + 1);
  for (const word of text
    .toLowerCase()
    .match(/[\p{Script=Han}]+|[a-z0-9]+/gu) ?? []) {
    if (/^[a-z0-9]/.test(word)) {
      add(word);
      continue;
    }
    const chars = [...word];
    for (let i = 1; i < chars.length; i++) add(chars[i - 1] + chars[i]);
  }
  return counts;
}

/**
 * @param {Array<{id: string, title: string}>} topics
 * @param {string} question
 * @returns {Array<{topic: {id: string, title: string}, score: number, matches: string[]}>}
 */
export function rankPassages(topics, question) {
  const words = [...tokenize(question).keys()].sort();
  const docs = topics.map((topic) => {
    const freq = tokenize(topic.title + "。" + excerpts[topic.id]);
    return {
      topic,
      freq,
      length: [...freq.values()].reduce((n, f) => n + f, 0),
    };
  });
  const avg = docs.reduce((n, d) => n + d.length, 0) / docs.length;
  const idf = new Map(
    words.map((w) => [
      w,
      Math.log(
        (docs.length + 1) / (docs.filter((d) => d.freq.has(w)).length + 0.5),
      ),
    ]),
  );
  return docs
    .map(({ topic, freq, length }) => {
      const matches = words.filter((w) => freq.has(w));
      const score = matches.reduce((sum, w) => {
        const tf = freq.get(w);
        return (
          sum +
          (idf.get(w) * tf * 2.2) / (tf + 1.2 * (0.25 + (0.75 * length) / avg))
        );
      }, 0);
      return { topic, score, matches };
    })
    .sort((a, b) => b.score - a.score);
}

export function documentMatch(topics, question) {
  const [first, second] = rankPassages(topics, question);
  const gap = first.score - second.score;
  return {
    match: first.score >= 3.5 && gap >= 1 ? first.topic : undefined,
    trace: "BM25 " + first.score.toFixed(2) + "，领先 " + gap.toFixed(2),
  };
}
