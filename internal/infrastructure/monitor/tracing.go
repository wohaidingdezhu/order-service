package monitor

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"order-service/internal/telemetry"
)

// LabProvider 仅供隔离 Compose 实验。使用容器内网的 OTLP HTTP 接收端，主机只开放查询 UI。
// 队列满时允许丢弃追踪数据。导出失败不能让订单等待或改变事务结果。
func LabProvider(ctx context.Context) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpoint("jaeger:4318"),
		otlptracehttp.WithInsecure(), otlptracehttp.WithURLPath("/v1/traces"),
		otlptracehttp.WithTimeout(2*time.Second))
	if err != nil {
		return nil, err
	}
	return sdktrace.NewTracerProvider(
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", telemetry.Scope))),
		sdktrace.WithBatcher(exporter, sdktrace.WithBatchTimeout(300*time.Millisecond),
			sdktrace.WithMaxQueueSize(2048), sdktrace.WithMaxExportBatchSize(256))), nil
}

// TraceRequests 在 HTTP 边界创建本地根跨度。路由模板来自 Gin，不信任外部传入的追踪标识。
// 只采集订单、Agent 路由。登录、心跳和未匹配地址均不采集。
func TraceRequests(provider trace.TracerProvider) gin.HandlerFunc {
	tracer := provider.Tracer(telemetry.Scope)
	return func(c *gin.Context) {
		route := c.FullPath()
		switch route {
		case "/v2/orders", "/v2/agent/runs", "/v2/agent/runs/:id", "/v2/agent/runs/:id/:command":
		default:
			c.Next()
			return
		}
		ctx, span := tracer.Start(c.Request.Context(), c.Request.Method+" "+route, trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		c.Header("X-Trace-ID", span.SpanContext().TraceID().String())
		c.Next()
		status := c.Writer.Status()
		span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= 500 {
			span.SetStatus(codes.Error, "server error")
		}
	}
}
