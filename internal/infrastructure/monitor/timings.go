package monitor

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"order-service/internal/telemetry"
)

// Timings 同时满足三个接口。编译期检查可防止升级 pgx 后悄悄丢失其中一种采样。
type Timings struct {
	agentMetrics
	stages *prometheus.HistogramVec
	db     *prometheus.HistogramVec
	flash  *prometheus.HistogramVec
}

var _ pgx.BatchTracer = (*Timings)(nil)
var _ pgx.QueryTracer = (*Timings)(nil)
var _ pgxpool.AcquireTracer = (*Timings)(nil)

func NewTimings() *Timings {
	t := &Timings{
		agentMetrics: newAgentMetrics(),
		stages:       newCheckoutStages(),
		db: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "shiwu_db_duration_seconds", Help: "Client-side pgx pool acquisition or statement / batch latency.",
			Buckets: []float64{.00001, .0001, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2, 5, 10},
		}, []string{"operation", "result"}),
		flash: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "shiwu_flash_settlement_seconds", Help: "Elapsed database time from claim creation to first settlement.",
			Buckets: []float64{.01, .05, .1, .25, .5, 1, 2, 5, 10, 30, 60, 120, 180, 300},
		}, []string{"phase"}),
	}
	// 低流量实验中首笔结算也要能与上一次抓取的零值做差。
	for _, phase := range []string{"ordered", "sold_out", "expired"} {
		t.flash.WithLabelValues(phase)
	}
	return t
}

func (m *Metrics) RegisterTimings(t *Timings) {
	m.reg.MustRegister(t.db, t.stages, t.plans, t.modelTime, t.tokens)
	if m.queued != nil {
		m.reg.MustRegister(t.flash)
	}
}

// 每个操作在自己的 context 上保存起点，不在共享对象上存 start。私有键避免覆盖调用方数据。
type timerKey uint8

const (
	acquireKey timerKey = iota
	queryKey
	lockKey
	batchKey
)

func (t *Timings) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return context.WithValue(ctx, acquireKey, time.Now())
}
func (t *Timings) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, d pgxpool.TraceAcquireEndData) {
	t.observe(ctx, acquireKey, "acquire", d.Err)
}
func (t *Timings) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	// 只保留分类。语句含 FOR UPDATE 代表请求加锁，不等于实际发生过锁等待。
	if strings.Contains(data.SQL, "FOR UPDATE") {
		ctx = context.WithValue(ctx, lockKey, true)
	}
	return context.WithValue(ctx, queryKey, time.Now())
}
func (t *Timings) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	// 只从返回的命令标签归类。SQL 原文、参数、错误内容和动态 ID 都不能成为指标标签。
	t.observe(ctx, queryKey, operation(d.CommandTag), d.Err)
}
func operation(tag pgconn.CommandTag) string {
	switch {
	case tag.Select():
		return "select"
	case tag.Insert():
		return "insert"
	case tag.Update():
		return "update"
	case tag.Delete():
		return "delete"
	default:
		return "other"
	}
}
func (t *Timings) observe(ctx context.Context, key timerKey, op string, err error) {
	start, ok := ctx.Value(key).(time.Time)
	if !ok {
		return
	}
	end := time.Now()
	elapsed := end.Sub(start)
	traceOp := op
	if key == queryKey && ctx.Value(lockKey) == true {
		traceOp = "select_for_update"
	}
	telemetry.Database(ctx, traceOp, start, end, err != nil)
	result := "ok"
	if err != nil {
		result = "error"
	}
	t.db.WithLabelValues(op, result).Observe(elapsed.Seconds())
}

// Settled 只记录首次结算，不把 RabbitMQ 重投次数当作订单数量。
func (t *Timings) Settled(phase string, seconds float64) {
	switch phase {
	case "ordered", "sold_out", "expired":
		t.flash.WithLabelValues(phase).Observe(seconds)
	}
}

// 下单会用 SendBatch 一次发送“领取幂等锁”和“查历史订单”。计时到结果集关闭，
// 只记录整批耗时，避免把读取每条结果的时间误当成各条 SQL 在数据库内的执行时间。
func (t *Timings) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return context.WithValue(ctx, batchKey, time.Now())
}
func (*Timings) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (t *Timings) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceBatchEndData) {
	t.observe(ctx, batchKey, "batch", d.Err)
}
