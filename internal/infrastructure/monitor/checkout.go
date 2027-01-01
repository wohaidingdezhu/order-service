package monitor

import (
	"context"
	"errors"

	"github.com/prometheus/client_golang/prometheus"

	"order-service/internal/entity"
	"order-service/internal/usecase/checkout"
)

func newCheckoutStages() *prometheus.HistogramVec {
	h := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "shiwu_checkout_stage_seconds",
		Help:    "Time spent in admission and repository per executing checkout attempt.",
		Buckets: []float64{.00001, .0001, .0005, .001, .0025, .005, .01, .025, .05, .075, .1, .15, .25, .5, 1, 2, 4},
	}, []string{"stage", "result"})
	// 首次采集就有零值，下一次采集才能看见低流量环境里的第一笔增长。
	for _, result := range []string{"ok", "canceled", "busy", "error"} {
		h.WithLabelValues("admission", result)
		if result != "busy" {
			h.WithLabelValues("repository", result)
		}
	}
	h.WithLabelValues("repository", "out_of_stock")
	h.WithLabelValues("repository", "rejected")
	return h
}

// Checkout 只使用固定标签。拒绝和排队取消没有执行 SQL，不能让它们拉低仓储延迟。
func (t *Timings) Checkout(a checkout.Attempt) {
	result := "ok"
	// 库存不足、商品不存在和意图冲突属于预期业务结果，避免把正常售罄误报为系统错误。
	switch {
	case errors.Is(a.Err, context.Canceled), errors.Is(a.Err, context.DeadlineExceeded):
		result = "canceled"
	case !a.Admitted && errors.Is(a.Err, entity.ErrCheckoutBusy):
		result = "busy"
	case a.Admitted && errors.Is(a.Err, entity.ErrStock):
		result = "out_of_stock"
	case a.Admitted && (errors.Is(a.Err, entity.ErrProduct) || errors.Is(a.Err, entity.ErrKey) || errors.Is(a.Err, entity.ErrInvalid)):
		result = "rejected"
	case a.Err != nil:
		result = "error"
	}
	if a.Admitted {
		t.stages.WithLabelValues("repository", result).Observe(a.Repository.Seconds())
		// 事务失败时，准入步骤本身仍然成功。
		result = "ok"
	}
	t.stages.WithLabelValues("admission", result).Observe(a.Admission.Seconds())
}
