package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"order-service/internal/infrastructure/knowledge"
)

// 同一组问题分别跑旧版、离线版和真实混合检索。空标签表示应拒答。
func TestLocalRetrieval(t *testing.T) {
	if os.Getenv("TEST_GUIDE") != "1" {
		t.Skip("make guide-test")
	}
	store, err := knowledge.Open(t.Context(), Documents())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Index(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"eval.json", "paraphrases.json", "challenge.json"} {
		data, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		var samples [][2]string
		if err = json.Unmarshal(data, &samples); err != nil {
			t.Fatal(err)
		}
		var correct, wrongAnswer [3]int
		for _, pair := range samples {
			q, want := pair[0], pair[1]
			var got [3]string
			if hits := retrieve(q); len(hits) > 0 {
				got[0] = hits[0].ID
			}
			start := time.Now()
			if hits := keywordHits(q); len(hits) > 0 {
				got[1], got[2] = hits[0].ID, hits[0].ID
			} else {
				offline, _ := supplement(t.Context(), q, nil)
				hybrid, err := supplement(t.Context(), q, store.Search)
				if err != nil || strings.Contains(hybrid.Trace, "不可用") {
					t.Fatalf("真实检索失败 %s %v", hybrid.Trace, err)
				}
				got[1], got[2] = offline.Topic, hybrid.Topic
				t.Logf("%s → %q，预期 %q，%s，%s", q, got, want, hybrid.Trace, time.Since(start).Round(time.Millisecond))
			}
			for i, id := range got {
				if id == want {
					correct[i]++
				} else if id != "" {
					wrongAnswer[i]++
				}
			}
		}
		t.Logf("%s 共 %d 题，旧关键词 / 离线 / 混合，正确数 %v，给错主题数 %v", filename, len(samples), correct, wrongAnswer)
		if correct[2] < correct[1] || wrongAnswer[2] > 0 || (filename == "paraphrases.json" && correct[2] == correct[1]) {
			t.Error("混合检索发生回退")
		}
	}
}

func TestSearchRules(t *testing.T) {
	const q = "商品列表为什么显示旧数量"
	mock := func(id string, score, gap float64, err error) Search {
		return func(context.Context, string) (string, float64, float64, error) { return id, score, gap, err }
	}
	for _, tc := range []struct {
		question     string
		search       Search
		want, marker string
	}{
		{q, nil, "cache", "BM25"},
		{q, mock("cache", .7, .1, nil), "cache", "混合检索"},
		{q, mock("points", .7, .1, nil), "", "不一致"},
		{q, mock("", 0, 0, errors.New("offline")), "cache", "回退"},
		{"买满一百能少付十块吗", mock("coupon", .7, .1, nil), "coupon", "语义检索"},
		{"可以改地址吗", mock("shipping", .4, .1, nil), "", "未命中"},
		{"支持货到付款吗", mock("expiry", .6, .01, nil), "", "未命中"},
		{"不明问题", mock("未登记", .7, .1, nil), "", "未命中"},
	} {
		e, err := supplement(t.Context(), tc.question, tc.search)
		if err != nil || e.Topic != tc.want || !strings.Contains(e.Source+e.Trace, tc.marker) {
			t.Errorf("%s %+v %v", tc.question, e, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err := supplement(ctx, q, func(context.Context, string) (string, float64, float64, error) { cancel(); return "", 0, 0, ctx.Err() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("取消后不能继续回答")
	}
}
