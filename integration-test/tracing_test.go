package integration_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	"order-service/internal/infrastructure/monitor"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

// 使用真实 Gin 和 PostgreSQL，仅把远端导出器换成内存记录器，让 CI 能验证每个父子关系。
func TestTracing(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := trace.NewTracerProvider(trace.WithSpanProcessor(rec))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	l := setupWithTracer(t, monitor.NewTimings())
	shop := &checkout.Service{Repository: shopdb.Store{DB: l.db}}
	shop.Plan = func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
		return entity.ToolChoice{Tool: "untrusted-choice", Usage: &entity.TokenUsage{Input: 103, Output: 8}}, nil
	}
	l.router = v1.New(order.New(persistent.New(l.db)), l.db.Ping, accounts, shop, nil, nil, monitor.TraceRequests(tp))
	l.login(t)
	if len(rec.Ended()) != 0 {
		t.Fatal("登录或后台 SQL 被采集")
	}
	w := l.checkout("a", "", "private-key", basket)
	expect(t, w, 201)
	id := w.Header().Get("X-Trace-ID")
	if len(id) != 32 {
		t.Fatal("缺少服务端追踪编号")
	}
	seen := map[string]trace.ReadOnlySpan{}
	for _, s := range rec.Ended() {
		if s.SpanContext().TraceID().String() != id {
			t.Fatal("子跨度脱离了请求")
		}
		seen[s.Name()] = s
	}
	for child, parent := range map[string]string{"checkout.admission": "POST /v2/orders", "checkout.repository": "POST /v2/orders",
		"db.acquire": "checkout.repository", "db.batch": "checkout.repository", "db.select_for_update": "checkout.repository", "db.insert": "checkout.repository"} {
		if seen[child] == nil || seen[parent] == nil || seen[child].Parent().SpanID() != seen[parent].SpanContext().SpanID() {
			t.Error("父子关系错误", child)
		}
	}
	readRun(t, l.runRequest("a", "", `{"order_id":1}`))
	first := l.advance(t, 1, "step", 0)
	if first.Steps[0].Source != "规则回退" || first.Steps[0].Inference == nil || first.Steps[0].Inference.Usage == nil || first.Steps[0].Inference.Usage.Input != 103 {
		t.Fatal("未拦截非法工具")
	}
	l.advance(t, 1, "step", 1)
	l.advance(t, 1, "step", 2)
	l.advance(t, 1, "approve", 3)
	before := len(rec.Ended())
	l.advance(t, 1, "approve", 3)
	event := false
	measured := 0
	for i, s := range rec.Ended() {
		if s.Name() == "agent.plan" {
			for _, a := range s.Attributes() {
				if a.Key == "agent.input_tokens" && a.Value.AsInt64() == 103 {
					measured++
				}
			}
		}
		fields := fmt.Sprint(s.Name(), s.Attributes(), s.Events(), s.Status())
		for _, secret := range []string{"private-key", "untrusted-choice", "GO-MUG", "SAVE10", "/runs/1/", l.access["a"], "SELECT ", "INSERT INTO", "订单 #"} {
			if strings.Contains(fields, secret) {
				t.Fatal("原始字段进入追踪")
			}
		}
		if i >= before {
			if strings.HasPrefix(s.Name(), "agent.commit.") || s.Name() == "db.insert" || s.Name() == "db.update" {
				t.Fatal("重放发生写入")
			}
			for _, e := range s.Events() {
				event = event || e.Name == "agent.replay"
			}
		}
	}
	if measured != 2 {
		t.Fatal("应有两次模型计量，实际", measured)
	}
	if !event {
		t.Fatal("重放标志缺失")
	}
	l.reconcile(t, 10, 5, 4, 2)
	// 只在测试 schema 验证慢查询阈值，不依赖 Jaeger 网络时序。
	ctx, root := tp.Tracer("test").Start(t.Context(), "test")
	defer root.End()
	if _, err := l.db.Exec(ctx, "SELECT pg_sleep(0.06)"); err != nil {
		t.Fatal(err)
	}
	for _, s := range rec.Ended()[before:] {
		if s.Name() == "db.select" && s.EndTime().Sub(s.StartTime()) >= 50*time.Millisecond {
			for _, a := range s.Attributes() {
				if a.Key == "db.slow" && a.Value.AsBool() {
					return
				}
			}
		}
	}
	t.Fatal("未标记慢查询")
}
