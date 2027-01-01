package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"order-service/internal/entity"
)

// 两套路由和两套进程内合并器，共享同一 PostgreSQL。验证不能只靠内存做幂等。
func TestConcurrentAcrossRouters(t *testing.T) {
	first := setup(t)
	second := lab{db: first.db}
	second.restartAgent(t, nil)
	routers := []lab{first, second}
	replies := burst(24, func(i int) *httptest.ResponseRecorder {
		body := basket
		if i%3 == 0 {
			body = `{"items":[{"sku":"GO-BOOK","quantity":1},{"sku":"GO-MUG","quantity":2}],"coupon":"SAVE10"}`
		}
		return routers[i%2].checkout("a", "", "same", body)
	})
	created := 0
	for _, w := range replies {
		if w.Code == 201 {
			created++
		} else {
			expect(t, w, 200)
		}
		var o entity.Checkout
		if json.Unmarshal(w.Body.Bytes(), &o) != nil || o.ID != 1 || o.Total != 10880 {
			t.Fatal("重试结果不一致")
		}
	}
	if created != 1 {
		t.Fatal(created)
	}
	first.reconcile(t, 9, 3, 2, 1)
	readRun(t, first.runRequest("a", "", `{"order_id":1}`))
	for i := range 3 {
		first.advance(t, 1, "step", i)
	}
	// 同一决定可重放，相反决定必须冲突。两个实例各自都收到两种命令。
	wins := 0
	for _, w := range burst(16, func(i int) *httptest.ResponseRecorder {
		action := []string{"approve", "reject"}[i%2]
		return routers[i/2%2].runRequest("a", "/1/"+action, `{"version":3}`)
	}) {
		if w.Code == 200 {
			wins++
		} else {
			expect(t, w, 409)
		}
	}
	if wins != 8 {
		t.Fatal("同一任务不应有两个审批结果", wins)
	}
	var phase, status string
	if err := first.db.QueryRow(t.Context(), "SELECT phase,status FROM agent_runs JOIN checkouts ON checkout_id=checkouts.id").Scan(&phase, &status); err != nil {
		t.Fatal(err)
	}
	switch phase + "/" + status {
	case "done/cancelled":
		first.reconcile(t, 10, 5, 4, 2)
	case "rejected/pending":
		first.reconcile(t, 9, 3, 2, 1)
	default:
		t.Fatal(phase, status)
	}
}

func TestConcurrentAgentBusy(t *testing.T) {
	l := setup(t)
	started, release := make(chan struct{}), make(chan struct{})
	l.restartAgent(t, func(ctx context.Context, _ string, _ []string, _ []string) (entity.ToolChoice, error) {
		select {
		case <-started:
			// 只有第一个任务真正退出，第二个任务的下一检查点才能重新获得模型名额。
			return entity.ToolChoice{Tool: "count_items"}, nil
		default:
			close(started)
		}
		select {
		case <-ctx.Done():
			return entity.ToolChoice{}, ctx.Err()
		case <-release:
			return entity.ToolChoice{Tool: "count_items"}, nil
		}
	})
	for i := 1; i <= 2; i++ {
		expect(t, l.checkout("a", "", fmt.Sprint(i), basket), 201)
		readRun(t, l.runRequest("a", "", fmt.Sprintf(`{"order_id":%d}`, i)))
	}
	reply := make(chan *httptest.ResponseRecorder, 1)
	go func() { reply <- l.runRequest("a", "/1/step", `{"version":0}`) }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("规划器未启动")
	}
	expect(t, l.runRequest("a", "/1/step", `{"version":0}`), 409)
	expect(t, l.runRequest("b", "/1/step", `{"version":0}`), 404)
	// 同一个任务编号下错误的用户或版本都不能触发取消。
	expect(t, l.runRequest("b", "/1/stop", `{"version":0}`), 404)
	expect(t, l.runRequest("a", "/1/stop", `{"version":1}`), 409)
	other := l.advance(t, 2, "step", 0)
	if other.Steps[0].Source != "模型忙 · 规则回退" || other.Steps[0].Inference != nil {
		t.Fatal(other)
	}
	// 终止不需要等待慢模型。旧结果返回后也不能复活已终止的任务。
	if l.advance(t, 1, "stop", 0).Phase != "stopped" {
		t.Fatal("终止失败")
	}
	select {
	case w := <-reply:
		expect(t, w, 409)
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("终止已提交，模型仍然占用名额")
	}
	// 任务二刚才使用规则执行了 inspect_order，剩余候选有 count_items 和 read_cancel_rule。
	next := l.advance(t, 2, "step", 1)
	if next.Steps[1].Source != "本机 Qwen" || next.Steps[1].Tool != "count_items" {
		t.Fatal("模型名额未恢复")
	}
	l.restartAgent(t, nil)
	expect(t, l.runRequest("a", "/1/step", `{"version":0}`), 409)
	l.reconcile(t, 8, 1, 4, 2)
}

// 只按幂等键合并会吞掉不同内容的冲突，甚至把第一位买家的订单返回给另一位买家。
func TestConcurrentBasketIsolation(t *testing.T) {
	l := setup(t)
	replies := burst(32, func(i int) *httptest.ResponseRecorder {
		user := []string{"a", "b"}[i%2]
		qty := 1 + i/2%2
		return l.checkout(user, "", "shared", fmt.Sprintf(`{"items":[{"sku":"GO-BOOK","quantity":%d}]}`, qty))
	})
	var created, matched, conflicts int
	for _, w := range replies {
		switch w.Code {
		case 201:
			created++
		case 200:
			matched++
		case 409:
			if !strings.Contains(w.Body.String(), "key_conflict") {
				t.Fatal(w.Body.String())
			}
			conflicts++
		default:
			t.Fatal(w.Code)
		}
	}
	if created != 2 || matched != 14 || conflicts != 16 {
		t.Fatal(created, matched, conflicts)
	}
	var a, b entity.CheckoutPage
	for user, p := range map[string]*entity.CheckoutPage{"a": &a, "b": &b} {
		if err := json.Unmarshal(expect(t, l.checkout(user, "", "", ""), 200), p); err != nil || len(p.Items) != 1 {
			t.Fatal(user, err)
		}
	}
	if a.Items[0].ID == b.Items[0].ID {
		t.Fatal("买家之间复用了同一笔订单")
	}
	l.reconcile(t, 10-a.Items[0].Items[0].Quantity-b.Items[0].Items[0].Quantity, 5, 2, 2)
}
