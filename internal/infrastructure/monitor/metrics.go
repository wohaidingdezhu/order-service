// Package monitor 只暴露聚合计数。每个应用实例独享注册表，测试与重启不会重复注册。
package monitor

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Admission interface{ AdmissionStats() (int, int) }
type Breaker interface{ BreakerStats() (bool, uint64) }

type Metrics struct {
	reg                                 *prometheus.Registry
	requests                            *prometheus.CounterVec
	duration                            *prometheus.HistogramVec
	inflight                            prometheus.Gauge
	queued, unsettled, oldest, sampleOK prometheus.Gauge
}

func New(db *pgxpool.Pool, shop Admission, breaker Breaker) *Metrics {
	r := prometheus.NewRegistry()
	gauge := func(name, help string) prometheus.Gauge {
		g := prometheus.NewGauge(prometheus.GaugeOpts{Name: "shiwu_" + name, Help: help})
		r.MustRegister(g)
		return g
	}
	m := &Metrics{
		reg:      r,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "shiwu_http_requests_total", Help: "Completed API requests by route template and status."}, []string{"method", "route", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "shiwu_http_duration_seconds", Help: "API response latency including queuing.", Buckets: []float64{.001, .0025, .005, .01, .02, .05, .1, .2, .5, 1, 2, 4, 8, 16}}, []string{"method", "route"}),
		inflight: gauge("http_inflight", "Requests currently inside Gin."),
	}
	r.MustRegister(m.requests, m.duration, collectors.NewGoCollector(collectors.WithGoCollectorRuntimeMetrics(
		collectors.GoRuntimeMetricsRule{Matcher: regexp.MustCompile(`^/sched/latencies:seconds$`)})))
	observe := func(name, help string, read func() float64) {
		r.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "shiwu_" + name, Help: help}, read))
	}
	observe("checkout_active", "V2 checkout attempts admitted.", func() float64 { v, _ := shop.AdmissionStats(); return float64(v) })
	observe("checkout_waiting", "V2 checkout attempts waiting before taking a connection.", func() float64 { _, v := shop.AdmissionStats(); return float64(v) })
	observe("db_acquired", "Connections currently checked out.", func() float64 { return float64(db.Stat().AcquiredConns()) })
	observe("db_limit", "Connection pool limit.", func() float64 { return float64(db.Stat().MaxConns()) })
	r.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "shiwu_db_wait_seconds_total", Help: "Accumulated wait for successful acquisitions from an empty pool."}, func() float64 { return db.Stat().EmptyAcquireWaitTime().Seconds() }))
	if breaker != nil {
		m.queued = gauge("flash_queued", "Claims awaiting the order transaction.")
		m.unsettled = gauge("flash_unsettled", "Terminal claims awaiting settlement.")
		m.oldest = gauge("flash_oldest_seconds", "Age of oldest unfinished claim, including settlement.")
		m.sampleOK = gauge("flash_sample_ok", "One when the latest backlog query succeeded.")
		observe("flash_breaker_open", "One when new reservations are restricted.", func() float64 {
			open, _ := breaker.BreakerStats()
			if open {
				return 1
			}
			return 0
		})
		r.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "shiwu_flash_short_circuits_total", Help: "Reservation requests rejected before Redis."}, func() float64 { _, n := breaker.BreakerStats(); return float64(n) }))
	}
	return m
}

// Middleware 只记录模板。未知路径和任意 HTTP 动词归一化，避免一条请求创建一组新时间序列。
func (m *Metrics) Middleware(c *gin.Context) {
	start := time.Now()
	m.inflight.Inc()
	defer m.inflight.Dec()
	c.Next()
	route, method := c.FullPath(), c.Request.Method
	if route == "" {
		route = "unmatched"
		method = "OTHER"
	}
	m.requests.WithLabelValues(method, route, strconv.Itoa(c.Writer.Status())).Inc()
	m.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
}

// Sample 从未结算记录的部分索引读取积压。查询失败保留上次成功值，并把样本标为无效。
func (m *Metrics) Sample(ctx context.Context, db *pgxpool.Pool) {
	if m.sampleOK == nil {
		return
	}
	work, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var waiting, final int
	var age float64
	err := db.QueryRow(work, `SELECT count(*) FILTER (WHERE phase='queued'),
 count(*) FILTER (WHERE phase<>'queued'),
 greatest(0,extract(epoch FROM now()-min(created_at)))::float8
 FROM flash_claims WHERE settled_at IS NULL`).Scan(&waiting, &final, &age)
	if err != nil {
		m.sampleOK.Set(0)
		return
	}
	m.queued.Set(float64(waiting))
	m.unsettled.Set(float64(final))
	m.oldest.Set(age)
	m.sampleOK.Set(1)
}

func (m *Metrics) Run(ctx context.Context, db *pgxpool.Pool) {
	if m.sampleOK == nil {
		return
	}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		m.Sample(ctx, db)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// 独立监听器不注册业务 API，也不使用带调试端点的默认 ServeMux。
func (m *Metrics) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{MaxRequestsInFlight: 2}))
	return mux
}
