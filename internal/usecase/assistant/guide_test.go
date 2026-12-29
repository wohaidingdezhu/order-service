package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"order-service/internal/entity"
)

func TestGuideDataset(t *testing.T) {
	data, err := os.ReadFile("eval.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]string
	if err = json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("缺少评测样例")
	}
	for _, tc := range cases {
		hits := retrieve(tc[0])
		id := ""
		if len(hits) > 0 {
			id = hits[0].ID
		}
		if id != tc[1] {
			t.Errorf("%s 首选 %q，期望 %q", tc[0], id, tc[1])
		}
	}
	t.Logf("共 %d 条检索样例", len(cases))
}

func TestGuideRankingAndFallback(t *testing.T) {
	actor := entity.Actor{ID: "alice", Role: entity.Buyer}
	for _, tc := range []struct {
		index int
		err   error
		want  string
	}{
		{0, nil, ""}, {1, nil, "refund"}, {-1, nil, "points"}, {5, nil, "points"}, {1, errors.New("offline"), "points"},
	} {
		tools := Tools{Rank: func(_ context.Context, q string, titles []string) (int, error) {
			if len(titles) != 2 || strings.Contains(q, actor.ID) {
				t.Fatal("只传入候选标题和问题")
			}
			return tc.index, tc.err
		}}
		var results []Event
		err := tools.Run(t.Context(), actor, Query{Intent: "guide", Question: "退款后积分怎么算"}, func(e Event) error {
			if e.Kind == "result" {
				results = append(results, e)
			}
			return nil
		})
		if err != nil || len(results) != 2 || results[0].Topic != "points" || results[0].Text != findTopic("points").Answer {
			t.Fatalf("主结果被覆盖 %+v %v", results, err)
		}
		extra := results[1]
		if tc.want == "refund" && (extra.Topic != "refund" || extra.Text != findTopic("refund").Answer) {
			t.Fatal("未返回候选资料")
		}
		if tc.want == "points" && !strings.Contains(extra.Source, "回退") {
			t.Fatal("没有标明回退")
		}
		if tc.index == 0 && (extra.Topic != "" || !strings.Contains(extra.Source, "Qwen")) {
			t.Fatal("重复输出同一条资料")
		}
	}
}
