package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	"order-service/internal/infrastructure/ollama"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/agent"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

func (l lab) runRequest(user, path, body string) *httptest.ResponseRecorder {
	method := "POST"
	if body == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, "/v2/agent/runs"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+l.access[user])
	w := httptest.NewRecorder()
	l.router.ServeHTTP(w, r)
	return w
}

func readRun(t *testing.T, w *httptest.ResponseRecorder) entity.Run {
	t.Helper()
	var run entity.Run
	if err := json.Unmarshal(expect(t, w, 200), &run); err != nil || run.ID == 0 {
		t.Fatalf("任务无效 %v", err)
	}
	return run
}

func (l lab) advance(t *testing.T, id int64, cmd string, version int) entity.Run {
	t.Helper()
	return readRun(t, l.runRequest("a", fmt.Sprintf("/%d/%s", id, cmd), fmt.Sprintf(`{"version":%d}`, version)))
}

// 重建 Gin、会话和规划器，只复用数据库。模拟服务重启后从已提交步骤继续。
func (l *lab) restartAgent(t *testing.T, plan agent.Planner) {
	l.router = v1.New(order.New(persistent.New(l.db)), l.db.Ping, accounts, &checkout.Service{Repository: shopdb.Store{DB: l.db}, Plan: plan}, nil, nil)
	l.login(t)
}

func TestAgentCheckpointRead(t *testing.T) {
	l := setup(t)
	expect(t, l.checkout("a", "", "new", basket), 201)
	expect(t, l.runRequest("a", "", `{"order_id":1}`), 200)
	expect(t, l.runRequest("", "/1", ""), 401)
	expect(t, l.runRequest("m", "/1", ""), 403)
	expect(t, l.runRequest("b", "/1", ""), 404)
	expect(t, l.runRequest("a", "/2", ""), 404)
	for _, path := range []string{"/0", "/-1", "/abc", "/9223372036854775808"} {
		expect(t, l.runRequest("a", path, ""), 400)
	}
	// 丢弃写响应体，调用方只能从持久化结果判断进度。
	expect(t, l.runRequest("a", "/1/step", `{"version":0}`), 200)
	l.restartAgent(t, nil)
	w := l.runRequest("a", "/1", "")
	r := readRun(t, w)
	if w.Header().Get("Cache-Control") != "no-store" || r.ID != 1 || r.Phase != "running" || len(r.Steps) != 1 {
		t.Fatal(r)
	}
	l.advance(t, r.ID, "step", len(r.Steps))
	l.advance(t, r.ID, "step", 2)
	expect(t, l.runRequest("a", "/1/approve", `{"version":3}`), 200)
	l.restartAgent(t, nil)
	// 即使多个标签页同时核对，也只能观察到一笔取消及其库存流水。
	for _, w := range burst(8, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "/1", "") }) {
		got := readRun(t, w)
		if got.ID != r.ID || got.Phase != "done" || len(got.Steps) != 4 || got.Steps[3].Tool != "cancel" {
			t.Fatal(got)
		}
	}
	l.reconcile(t, 10, 5, 4, 2)
}

func TestConcurrentAgentApproval(t *testing.T) {
	l := setup(t)
	expect(t, l.checkout("a", "", "new", basket), 201)
	const body = `{"order_id":1}`
	expect(t, l.runRequest("", "", ""), 401)
	expect(t, l.runRequest("s", "", body), 403)
	expect(t, l.runRequest("m", "", ""), 403)
	expect(t, l.runRequest("b", "", body), 404)
	for _, r := range burst(5, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "", body) }) {
		if got := readRun(t, r); got.ID != 1 || got.Phase != "running" {
			t.Fatal(got)
		}
	}
	expect(t, l.runRequest("a", "/1/approve", `{"version":0}`), 409)
	expect(t, l.runRequest("a", "/1/step", `{"version":0,"tool":"pay"}`), 400)
	expect(t, l.runRequest("b", "/1/step", `{"version":0}`), 404)
	if string(expect(t, l.runRequest("b", "", ""), 200)) != "[]" {
		t.Fatal("跨账号可见")
	}
	l.restartAgent(t, func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
		return entity.ToolChoice{Tool: "count_items"}, nil
	})
	wins := 0
	for _, w := range burst(6, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "/1/step", `{"version":0}`) }) {
		if w.Code == 200 {
			wins++
		} else {
			expect(t, w, 409)
		}
	}
	if wins != 1 {
		t.Fatal(wins)
	}
	l.restartAgent(t, nil)
	var saved []entity.Run
	if err := json.Unmarshal(expect(t, l.runRequest("a", "", ""), 200), &saved); err != nil || len(saved) != 1 || len(saved[0].Steps) != 1 || saved[0].Steps[0].Tool != "count_items" {
		t.Fatal(saved, err)
	}
	l.advance(t, 1, "step", 1)
	r := l.advance(t, 1, "step", 2)
	if r.Phase != "review" || r.Steps[2].Tool != "read_cancel_rule" {
		t.Fatal(r)
	}
	l.reconcile(t, 9, 3, 2, 1)
	expect(t, l.runRequest("b", "/1/approve", `{"version":3}`), 404)
	expect(t, l.runRequest("a", "/1/approve", `{"version":3,"action":"pay"}`), 400)
	for _, w := range burst(8, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "/1/approve", `{"version":3}`) }) {
		if r := readRun(t, w); r.Phase != "done" || len(r.Steps) != 4 || r.Steps[3].Tool != "cancel" {
			t.Fatal(r)
		}
	}
	expect(t, l.runRequest("a", "/1/reject", `{"version":3}`), 409)
	l.reconcile(t, 10, 5, 4, 2)
}

func TestAgentDecisions(t *testing.T) {
	for _, mode := range []string{"paid", "expired", "reject", "stop", "return", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			l := setup(t)
			expect(t, l.checkout("a", "", "new", basket), 201)
			if mode == "return" {
				for _, action := range []string{"pay", "ship", "receive"} {
					expect(t, l.checkout(operator(action), "/1/"+action, "", ""), 200)
				}
			}
			l.restartAgent(t, func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
				return entity.ToolChoice{Tool: "refund"}, nil
			})
			r := readRun(t, l.runRequest("a", "", `{"order_id":1}`))
			if mode == "stop" {
				if l.advance(t, r.ID, "stop", 0).Phase != "stopped" {
					t.Fatal("未终止")
				}
				expect(t, l.runRequest("a", "/1/step", `{"version":0}`), 409)
				l.reconcile(t, 9, 3, 2, 1)
				return
			}
			for i := range 3 {
				r = l.advance(t, r.ID, "step", i)
			}
			if r.Steps[0].Source != "规则回退" || r.Phase != "review" {
				t.Fatal(r)
			}
			switch mode {
			case "reject":
				if l.advance(t, 1, "reject", 3).Phase != "rejected" {
					t.Fatal("未拒绝")
				}
				expect(t, l.runRequest("a", "/1/approve", `{"version":3}`), 409)
				l.reconcile(t, 9, 3, 2, 1)
				return
			case "paid":
				expect(t, l.checkout("a", "/1/pay", "", ""), 200)
			case "expired":
				if _, err := l.db.Exec(t.Context(), "UPDATE checkouts SET expires_at=now()-interval '1 minute'"); err != nil {
					t.Fatal(err)
				}
			case "return":
				r = l.advance(t, 1, "approve", 3)
				if r.Phase != "done" || r.Steps[3].Tool != "return" {
					t.Fatal(r)
				}
				l.reconcile(t, 9, 3, 2, 5)
				expect(t, l.checkout("s", "/1/refund", "", ""), 200)
				l.reconcile(t, 10, 5, 4, 6)
				return
			case "rollback":
				// 让保存审批终态失败，前面已写入的库存和消息也必须回滚。
				if _, err := l.db.Exec(t.Context(), "ALTER TABLE agent_runs ADD CONSTRAINT fault CHECK(phase<>'done')"); err != nil {
					t.Fatal(err)
				}
				expect(t, l.runRequest("a", "/1/approve", `{"version":3}`), 500)
				l.reconcile(t, 9, 3, 2, 1)
				if _, err := l.db.Exec(t.Context(), "ALTER TABLE agent_runs DROP CONSTRAINT fault"); err != nil {
					t.Fatal(err)
				}
				if l.advance(t, 1, "approve", 3).Phase != "done" {
					t.Fatal("未恢复")
				}
				l.reconcile(t, 10, 5, 4, 2)
				return
			}
			if l.advance(t, 1, "approve", 3).Phase != "stale" {
				t.Fatal("没有拦截过时审批")
			}
		})
	}
}

// 真实模型验收单独启用，不能把规则回退当作成功调用模型。
func TestAgentModel(t *testing.T) {
	if os.Getenv("TEST_AGENT_MODEL") != "1" {
		t.Skip("make agent-test")
	}
	l := setup(t)
	var calls atomic.Int32
	planner := func(ctx context.Context, status string, completed, allowed []string) (entity.ToolChoice, error) {
		calls.Add(1)
		return ollama.Plan(ctx, status, completed, allowed)
	}
	l.restartAgent(t, planner)
	expect(t, l.checkout("a", "", "model", basket), 201)
	r := readRun(t, l.runRequest("a", "", `{"order_id":1}`))
	// 第一轮并发模拟多标签页。直接统计实际规划器入口，不能只靠成功的 HTTP 数推断调用次数。
	const concurrency = 16
	wins := 0
	for _, w := range burst(concurrency, func(int) *httptest.ResponseRecorder {
		return l.runRequest("a", "/1/step", `{"version":0}`)
	}) {
		if w.Code == 200 {
			wins++
			r = readRun(t, w)
		} else {
			expect(t, w, 409)
		}
	}
	if wins != 1 || calls.Load() != 1 {
		t.Fatalf("首步成功 %d 次，模型调用 %d 次", wins, calls.Load())
	}
	t.Logf("首步并发 %d，模型调用 %d，成功 %d", concurrency, calls.Load(), wins)
	l.restartAgent(t, planner)
	recovered := readRun(t, l.runRequest("a", "/1", ""))
	if !reflect.DeepEqual(recovered.Steps, r.Steps) {
		t.Fatal("重建服务后计量数据未恢复")
	}
	r = l.advance(t, r.ID, "step", 1)
	r = l.advance(t, r.ID, "step", 2)
	if r.Phase != "review" || len(r.Steps) != 3 {
		t.Fatal("未进入人工审批")
	}
	// 公开样本使用字段白名单，绝不复制订单快照、工具返回内容或身份。
	type point struct {
		Options   []string          `json:"options"`
		Tool      string            `json:"tool"`
		Inference *entity.Inference `json:"inference,omitempty"`
	}
	var points []point
	measured := 0
	for _, v := range r.Steps {
		points = append(points, point{v.Options, v.Tool, v.Inference})
		if len(v.Options) == 1 {
			if v.Inference != nil || v.Source != "规则" {
				t.Fatal("唯一候选不应请求模型")
			}
			t.Log("规则", v.Tool)
			continue
		}
		measured++
		m := v.Inference
		if v.Source != "本机 Qwen" || m == nil || m.Usage == nil || m.Usage.Input < 1 || m.Usage.Output < 1 {
			t.Fatal("没有得到真实模型决策或完整 Token 计量")
		}
		t.Logf("%s %s %dms 输入=%d 输出=%d", v.Source, v.Tool, m.DurationMS, m.Usage.Input, m.Usage.Output)
	}
	l.reconcile(t, 9, 3, 2, 1)
	l.restartAgent(t, planner)
	for range 2 {
		if l.advance(t, r.ID, "approve", 3).Phase != "done" {
			t.Fatal("未完成审批")
		}
	}
	if int(calls.Load()) != measured {
		t.Fatal("恢复或审批重复调用模型")
	}
	l.reconcile(t, 10, 5, 4, 2)
	if os.Getenv("EXPORT_AGENT_SAMPLE") == "1" {
		data, err := json.MarshalIndent(points, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile("../bin/agent-sample.json", append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
