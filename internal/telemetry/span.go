// Package telemetry 只依赖 OpenTelemetry API。应用层启动追踪，业务层无需知道 Jaeger 地址。
package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const Scope = "order-service"
const SlowQuery = 50 * time.Millisecond

// Start 沿请求 Context 找到父跨度。未开启追踪的服务和后台任务不创建孤立的子跨度。
// name 只能来自代码中的固定阶段名或已经过白名单校验的工具名。
func Start(ctx context.Context, name string) (context.Context, trace.Span) {
	parent := trace.SpanFromContext(ctx)
	if !parent.IsRecording() {
		return ctx, parent
	}
	return parent.TracerProvider().Tracer(Scope).Start(ctx, name)
}

// Database 在 pgx 操作结束后，使用已有计时起点补录跨度，避免再次计时。
// 不调用 RecordError，数据库错误可能包含查询参数、约束冲突值或内部路径。
func Database(ctx context.Context, op string, start, end time.Time, failed bool) {
	parent := trace.SpanFromContext(ctx)
	if !parent.IsRecording() {
		return
	}
	_, span := parent.TracerProvider().Tracer(Scope).Start(ctx, "db."+op, trace.WithSpanKind(trace.SpanKindClient), trace.WithTimestamp(start))
	if op != "acquire" && end.Sub(start) >= SlowQuery {
		span.SetAttributes(attribute.Bool("db.slow", true))
	}
	if failed {
		span.SetStatus(codes.Error, "database operation failed")
	}
	span.End(trace.WithTimestamp(end))
}
