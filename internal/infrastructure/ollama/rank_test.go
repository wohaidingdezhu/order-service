package ollama

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestBoundedChoice(t *testing.T) {
	for _, tc := range []struct {
		reply string
		ok    bool
	}{
		{`{"title":"B"}`, true}, {`{"title":"C"}`, false}, {`{"index":-1}`, false},
		{`{"index":"1"}`, false}, {`{}`, false}, {"not json", false},
	} {
		t.Run(tc.reply, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model    string
					Messages []struct{ Content string }
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) != 2 || body.Model != "qwen2.5:0.5b" || r.Header.Get("Authorization") != "" {
					t.Error("模型请求格式错误")
				}
				json.NewEncoder(w).Encode(map[string]any{"done": true, "message": map[string]string{"content": tc.reply}})
			}))
			defer server.Close()
			got, err := rank(t.Context(), server.URL, "测试", []string{"A", "B"})
			if (err == nil) != tc.ok || (tc.ok && got != 1) {
				t.Fatalf("got=%d err=%v", got, err)
			}
		})
	}
}

// 只有显式执行 make model-test 才访问本机模型，CI 不下载权重。语义命中率与协议失败分开记录。
func TestLocalModel(t *testing.T) {
	if os.Getenv("TEST_LOCAL_MODEL") != "1" {
		t.Skip("make model-test")
	}
	cases := []struct {
		question string
		titles   []string
		want     int
	}{
		{"退款后积分怎么算？", []string{"收货积分与退款扣回", "申请退货与客服退款"}, 0},
		{"退货流程怎么走？", []string{"收货积分与退款扣回", "申请退货与客服退款"}, 1},
		{"支付超时会自动取消吗？", []string{"支付期限与超时关单", "取消订单和释放库存"}, 0},
		{"商户怎么发货？", []string{"角色与账号隔离", "商户发货和买家收货"}, 1},
	}
	hits := 0
	for _, tc := range cases {
		start := time.Now()
		got, err := Rank(t.Context(), tc.question, tc.titles)
		if err != nil {
			t.Fatal(err)
		}
		if got == tc.want {
			hits++
		}
		t.Logf("%s → %s，耗时 %v", tc.question, tc.titles[got], time.Since(start))
	}
	t.Logf("本机语义样例命中 %d/%d", hits, len(cases))
}

// 计量与工具校验相互独立。模型报告非法名称时仍要计入已用资源，缺失计量时不编造数字。
func TestPlanUsage(t *testing.T) {
	for _, tc := range []struct {
		name, choice, counts string
		valid, measured      bool
	}{
		{"完整", "inspect_order", `"prompt_eval_count":109,"eval_count":11`, true, true},
		{"越权", "refund", `"prompt_eval_count":109,"eval_count":11`, false, true},
		{"缺失", "inspect_order", `"eval_count":11`, true, false},
		{"负数", "inspect_order", `"prompt_eval_count":-1,"eval_count":11`, true, false},
		{"超出预算", "inspect_order", `"prompt_eval_count":109,"eval_count":33`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"done":true,"message":{"content":"{\"title\":\"%s\"}"},%s}`, tc.choice, tc.counts)
			}))
			defer server.Close()
			got, err := plan(t.Context(), server.URL, "未查询", nil, []string{"inspect_order", "count_items"})
			if (err == nil) != tc.valid || (got.Usage != nil) != tc.measured || tc.valid && got.Tool != tc.choice || !tc.valid && got.Tool != "" {
				t.Fatal(got, err)
			}
			if u := got.Usage; u != nil && (u.Input != 109 || u.Output != 11) {
				t.Fatal(u)
			}
		})
	}
}
