package assistant

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Search 返回候选主题、余弦相似度、与第二名的差距。不会接收身份或历史对话。
type Search func(context.Context, string) (string, float64, float64, error)

var words = regexp.MustCompile(`[\p{Han}]+|[a-z0-9]+`)

// 中文用连续两字切词，英文和数字保留整词。查询词去重，避免重复提问抬高分数。
func terms(text string) map[string]int {
	result := map[string]int{}
	for _, word := range words.FindAllString(strings.ToLower(text), -1) {
		if word[0] < 128 {
			result[word]++
			continue
		}
		r := []rune(word)
		for i := 1; i < len(r); i++ {
			result[string(r[i-1:i+1])]++
		}
	}
	return result
}

type passage struct {
	id     string
	counts map[string]int
	length float64
}
type corpus struct {
	docs []passage
	freq map[string]int
	avg  float64
}

func buildCorpus() corpus {
	c := corpus{freq: map[string]int{}}
	docs := Documents()
	for _, t := range topics {
		p := passage{id: t.ID, counts: terms(docs[t.ID])}
		for word, n := range p.counts {
			p.length += float64(n)
			c.freq[word]++
		}
		c.avg += p.length
		c.docs = append(c.docs, p)
	}
	c.avg /= float64(len(c.docs))
	return c
}

var manual = buildCorpus()

// BM25 让少见词贡献更高的分值，并抑制长段落和重复词的影响。
func (c corpus) lexical(q string) (string, float64, float64) {
	query := terms(q)
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var id string
	var best, second float64
	for _, p := range c.docs {
		var score float64
		for _, w := range keys {
			tf := float64(p.counts[w])
			if tf == 0 {
				continue
			}
			idf := math.Log((float64(len(c.docs)) + 1) / (float64(c.freq[w]) + 0.5))
			score += idf * tf * 2.2 / (tf + 1.2*(0.25+0.75*p.length/c.avg))
		}
		if score > best {
			second, best, id = best, score, p.id
		} else if score > second {
			second = score
		}
	}
	return id, best, best - second
}

func keywordHits(question string) []Topic {
	// “过期”在登录场景属于会话，不能按未付款关单处理。
	if strings.Contains(question, "过期") && strings.Contains(question, "登录") {
		return []Topic{*findTopic("permission")}
	}
	return retrieve(question)
}

// 没有明确关键词才做补充检索。阈值是当前短手册的教学参数，变更语料后需重新评测。
func supplement(ctx context.Context, q string, search Search) (Event, error) {
	key, score, gap := manual.lexical(q)
	trace := fmt.Sprintf("BM25 %.2f，领先 %.2f", score, gap)
	source := "文档检索 · BM25"
	if score < 3.5 || gap < 1 {
		key = ""
	}
	if search != nil {
		bounded, cancel := context.WithTimeout(ctx, 4*time.Second)
		id, sim, lead, err := search(bounded, q)
		cancel()
		if ctx.Err() != nil {
			return Event{}, ctx.Err()
		}
		switch {
		case err != nil:
			trace += "。向量服务不可用，已回退到文档检索"
		default:
			trace += fmt.Sprintf("。向量相似度 %.3f，领先 %.3f", sim, lead)
			if sim >= 0.54 && lead >= 0.04 && findTopic(id) != nil {
				switch {
				case key == "":
					key = id
					source = "语义检索 · pgvector"
				case key == id:
					source = "混合检索 · BM25 + pgvector"
				default:
					key = ""
					trace += "。两种检索结果不一致"
				}
			}
		}
	}
	if t := findTopic(key); t != nil {
		return Event{Kind: "result", Topic: key, Text: t.Answer, Source: source, Trace: trace}, nil
	}
	return Event{Kind: "result", Text: "商店资料里没有找到依据。可以问满减券、支付期限、收货积分或退货流程。", Source: "未命中", Trace: trace}, nil
}
