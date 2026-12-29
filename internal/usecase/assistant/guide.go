package assistant

import (
	"context"
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
)

//go:embed topics.json
var content []byte

type Topic struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Doc     string   `json:"doc"`
	Terms   []string `json:"terms"`
	Answer  string   `json:"answer"`
	Example string   `json:"example"`
}

var topics = func() []Topic {
	var all []Topic
	if err := json.Unmarshal(content, &all); err != nil {
		panic(err)
	}
	return all
}()

// Rank 只接收问题和公开标题，返回候选下标。账号、令牌和实时工具结果不会传给模型。
type Rank func(context.Context, string, []string) (int, error)

func findTopic(id string) *Topic {
	for i := range topics {
		if topics[i].ID == id {
			return &topics[i]
		}
	}
	return nil
}

// 先用已维护的关键词召回，命中越多越靠前。同分时保持资料原顺序。
func retrieve(question string) []Topic {
	text := strings.ToLower(question)
	hits := []Topic{}
	score := map[string]int{}
	for _, item := range topics {
		for _, word := range item.Terms {
			if strings.Contains(text, word) {
				score[item.ID]++
			}
		}
		if score[item.ID] > 0 {
			hits = append(hits, item)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return score[hits[i].ID] > score[hits[j].ID] })
	return hits[:min(len(hits), 3)]
}

func (t Tools) guide(ctx context.Context, q Query, emit func(Event) error) error {
	if err := emit(Event{Kind: "tool", Text: "searchGuide(商店规则)"}); err != nil {
		return err
	}
	if item := findTopic(q.Topic); item != nil {
		return emit(Event{Kind: "result", Text: item.Example, Source: "上轮主题 · 示例", Topic: item.ID})
	}
	hits := keywordHits(q.Question)
	if len(hits) == 0 {
		if t.Search != nil {
			if err := emit(Event{Kind: "tool", Text: "searchDocuments(BM25 + pgvector)"}); err != nil {
				return err
			}
		}
		result, err := supplement(ctx, q.Question, t.Search)
		if err != nil {
			return err
		}
		return emit(result)
	}
	// 主答案来自可重复的关键词检索。小模型和主答案不一致时，只追加另一条有依据的资料。
	first := hits[0]
	if err := emit(Event{Kind: "result", Text: first.Answer, Source: "关键词检索", Topic: first.ID}); err != nil {
		return err
	}
	if t.Rank == nil || len(hits) < 2 {
		return nil
	}
	titles := make([]string, len(hits))
	for i, item := range hits {
		titles[i] = item.Title
	}
	if err := emit(Event{Kind: "tool", Text: "rerank(" + strings.Join(titles, "、") + ")"}); err != nil {
		return err
	}
	choice, err := t.Rank(ctx, q.Question, titles)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || choice < 0 || choice >= len(hits) {
		return emit(Event{Kind: "result", Text: "本机模型未返回有效选择，保留关键词结果。", Source: "关键词回退"})
	}
	if choice == 0 {
		return emit(Event{Kind: "result", Text: "模型也选择了「" + first.Title + "」。", Source: "本机 Qwen"})
	}
	extra := hits[choice]
	return emit(Event{Kind: "result", Text: extra.Answer, Source: "本机 Qwen · 补充资料", Topic: extra.ID})
}

//go:embed excerpts.json
var excerpts []byte

// Documents 从公开手册生成检索文本。只索引文档标题和原文，不索引用户的问题或订单。
func Documents() map[string]string {
	var docs map[string]string
	if err := json.Unmarshal(excerpts, &docs); err != nil {
		panic(err)
	}
	for _, t := range topics {
		if docs[t.ID] == "" {
			panic("缺少文档原文 " + t.ID)
		}
		docs[t.ID] = t.Title + "。" + docs[t.ID]
	}
	return docs
}

// ActionRule 让任务与问答使用同一份已登记的业务规则。
func ActionRule(action string) string {
	if action == "return" {
		return findTopic("refund").Answer
	}
	if action == "cancel" {
		return findTopic("cancel").Answer
	}
	return ""
}
