package monitor

import (
	"github.com/prometheus/client_golang/prometheus"
	"order-service/internal/usecase/agent"
)

// 计数与耗时分开。模型忙时走规则回退，没有发出 HTTP 请求，不能给延迟直方图塞一条 0。
type agentMetrics struct {
	plans     *prometheus.CounterVec
	modelTime prometheus.Histogram
	tokens    *prometheus.CounterVec
}

func newAgentMetrics() agentMetrics {
	m := agentMetrics{
		plans:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "shiwu_agent_plans_total", Help: "Agent planner attempts with more than one available tool."}, []string{"result"}),
		modelTime: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "shiwu_agent_model_seconds", Help: "Agent planner latency including transport and validation.", Buckets: []float64{.01, .05, .1, .25, .5, 1, 2, 4, 8, 12, 16}}),
		tokens:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "shiwu_agent_tokens_total", Help: "Reported agent tokens, excluding calls without complete usage."}, []string{"direction"}),
	}
	for _, r := range []string{"ok", "busy", "fallback", "canceled"} {
		m.plans.WithLabelValues(r)
	}
	for _, d := range []string{"input", "output"} {
		m.tokens.WithLabelValues(d)
	}
	return m
}

func (t *Timings) AgentPlan(s agent.PlanSample) {
	switch s.Result {
	case "busy":
		t.plans.WithLabelValues("busy").Inc()
		return
	case "ok", "fallback", "canceled":
		t.plans.WithLabelValues(s.Result).Inc()
	default:
		return
	}
	t.modelTime.Observe(s.Elapsed.Seconds())
	if u := s.Usage; u != nil && u.Input >= 0 && u.Output >= 0 {
		t.tokens.WithLabelValues("input").Add(float64(u.Input))
		t.tokens.WithLabelValues("output").Add(float64(u.Output))
	}
}
