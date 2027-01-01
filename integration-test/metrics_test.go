package integration_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	"order-service/internal/infrastructure/monitor"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/agent"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

type sampleBreaker struct{}

func (sampleBreaker) BreakerStats() (bool, uint64) { return true, 7 }

func TestMonitorIsolation(t *testing.T) {
	timings := monitor.NewTimings()
	l := setupWithTracer(t, timings)
	store := shopdb.Store{DB: l.db, OnSettled: timings.Settled}
	shop := &checkout.Service{Repository: store, OnAttempt: timings.Checkout, OnPlan: timings.AgentPlan,
		Plan: func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
			return entity.ToolChoice{Tool: "count_items", Usage: &entity.TokenUsage{Input: 109, Output: 11}}, nil
		}}
	m := monitor.New(l.db, shop, sampleBreaker{})
	m.RegisterTimings(timings)
	l.router = v1.New(order.New(persistent.New(l.db)), l.db.Ping, accounts, shop, nil, nil, m.Middleware)
	l.login(t)
	expect(t, l.checkout("a", "", "private-key", basket), 201)
	expect(t, l.checkout("a", "", "stock-key", `{"items":[{"sku":"GO-MUG","quantity":100}]}`), 409)
	expect(t, l.checkout("a", "/93838383/cancel", "", ""), 404)
	expect(t, l.auth("GET", "orders?status=private-query", l.access["a"]), 400)
	for _, path := range []string{"/metrics", "/debug/pprof/", "/private-id"} {
		w := httptest.NewRecorder()
		l.router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		expect(t, w, 404)
	}
	ctx := t.Context()
	claim, err := store.EnqueueFlash(ctx, "test-round", "private-user")
	if err != nil {
		t.Fatal(err)
	}
	m.Sample(ctx, l.db)
	read := func() string {
		r := httptest.NewRecorder()
		m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
		return string(expect(t, r, 200))
	}
	check := func(body string, values ...string) {
		t.Helper()
		for _, s := range values {
			if !strings.Contains(body, s) {
				t.Errorf("指标缺失 %q", s)
			}
		}
	}
	// 故意触发一次失败查询，确保数据库错误详情和语句中的内容不会泄漏到指标。
	if _, err := l.db.Exec(ctx, "SELECT 'private-sql', 1/0"); err == nil {
		t.Fatal("预期数据库返回错误")
	}
	if _, err := l.db.Exec(ctx, "SELECT pg_sleep(0.06)"); err != nil {
		t.Fatal(err)
	}
	readRun(t, l.runRequest("a", "", `{"order_id":1}`))
	for i := range 3 {
		l.advance(t, 1, "step", i)
	}
	// 先清点商品，后两步只有一个候选，三步中只应有一笔真实调用耗时。
	check(read(), `shiwu_agent_plans_total{result="ok"} 1`, "shiwu_agent_model_seconds_count 1",
		`shiwu_agent_tokens_total{direction="input"} 109`, `shiwu_agent_tokens_total{direction="output"} 11`)
	timings.AgentPlan(agent.PlanSample{Result: "busy"})
	timings.AgentPlan(agent.PlanSample{Result: "private-result"})
	timings.AgentPlan(agent.PlanSample{Result: "fallback", Usage: &entity.TokenUsage{Input: 7, Output: 3}})
	timings.AgentPlan(agent.PlanSample{Result: "canceled"})
	body := read()
	check(body, `shiwu_agent_plans_total{result="busy"} 1`, `shiwu_agent_plans_total{result="fallback"} 1`,
		`shiwu_agent_plans_total{result="canceled"} 1`, "shiwu_agent_model_seconds_count 3",
		`shiwu_agent_tokens_total{direction="input"} 116`, `shiwu_agent_tokens_total{direction="output"} 14`)
	check(body,
		`shiwu_checkout_stage_seconds_count{result="ok",stage="admission"} 2`,
		`shiwu_checkout_stage_seconds_count{result="ok",stage="repository"} 1`,
		`shiwu_checkout_stage_seconds_count{result="out_of_stock",stage="repository"} 1`,
		`shiwu_checkout_stage_seconds_count{result="error",stage="repository"} 0`,
		"go_sched_latencies_seconds_count", "go_memstats_heap_alloc_bytes", "go_gc_duration_seconds_count",
		`shiwu_db_duration_seconds_count{operation="acquire",result="ok"}`,
		`shiwu_db_duration_seconds_count{operation="select",result="ok"}`,
		`shiwu_db_duration_seconds_count{operation="batch",result="ok"}`,
		`shiwu_db_duration_seconds_count{operation="other",result="error"}`,
		`shiwu_flash_settlement_seconds_count{phase="ordered"} 0`)
	check(body, `shiwu_http_requests_total{code="404",method="POST",route="/v2/orders/:id/cancel"} 1`, `route="unmatched"`, "shiwu_flash_queued 1", "shiwu_flash_sample_ok 1", "shiwu_flash_breaker_open 1", "shiwu_flash_short_circuits_total 7", "shiwu_db_limit 12", "shiwu_http_inflight 0", "shiwu_http_duration_seconds_bucket")
	for _, secret := range []string{"private-result", "93838383", "private-user", "private-key", "private-sql", "division by zero", "private-query", "private-id", l.access["a"]} {
		if strings.Contains(body, secret) {
			t.Fatal("指标含动态标识或凭证")
		}
	}
	bad, cancel := context.WithCancel(ctx)
	cancel()
	m.Sample(bad, l.db)
	check(read(), "shiwu_flash_sample_ok 0", "shiwu_flash_queued 1")
	if _, err := store.FinishFlash(ctx, claim.ID); err != nil {
		t.Fatal(err)
	}
	m.Sample(ctx, l.db)
	check(read(), "shiwu_flash_sample_ok 1", "shiwu_flash_queued 0", "shiwu_flash_unsettled 1")
	// 模拟多个消费者同时重投。UPDATE 条件要保证只记录一次首次结算。
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := store.SettleFlash(ctx, claim.ID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	m.Sample(ctx, l.db)
	check(read(), "shiwu_flash_unsettled 0", "shiwu_flash_oldest_seconds 0", `shiwu_flash_settlement_seconds_count{phase="ordered"} 1`)
}
