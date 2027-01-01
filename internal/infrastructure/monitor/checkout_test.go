package monitor

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"order-service/internal/entity"
	"order-service/internal/usecase/checkout"
)

func TestCheckoutStages(t *testing.T) {
	m := NewTimings()
	reg := prometheus.NewRegistry()
	reg.MustRegister(m.stages)
	m.Checkout(checkout.Attempt{Err: entity.ErrCheckoutBusy})
	m.Checkout(checkout.Attempt{Admission: time.Second, Err: fmt.Errorf("排队: %w", context.DeadlineExceeded)})
	m.Checkout(checkout.Attempt{Admitted: true, Admission: 2 * time.Second, Repository: time.Second, Err: fmt.Errorf("库存: %w", entity.ErrStock)})
	m.Checkout(checkout.Attempt{Admitted: true, Repository: 2 * time.Second, Err: entity.ErrKey})
	m.Checkout(checkout.Attempt{Admitted: true, Repository: time.Second, Err: fmt.Errorf("事务中断")})
	m.Checkout(checkout.Attempt{Admitted: true, Repository: time.Second, Err: context.Canceled})
	m.Checkout(checkout.Attempt{Admitted: true, Repository: 3 * time.Second})
	families, err := reg.Gather()
	if err != nil || len(families) != 1 {
		t.Fatal("采集失败", err)
	}
	type sample struct {
		count   uint64
		seconds float64
	}
	want := map[string]sample{"admission/busy": {1, 0}, "admission/canceled": {1, 1}, "admission/ok": {5, 2}, "admission/error": {},
		"repository/out_of_stock": {1, 1}, "repository/rejected": {1, 2},
		"repository/error": {1, 1}, "repository/canceled": {1, 1}, "repository/ok": {1, 3}}
	for _, metric := range families[0].Metric {
		labels := map[string]string{}
		for _, l := range metric.Label {
			labels[l.GetName()] = l.GetValue()
		}
		key := labels["stage"] + "/" + labels["result"]
		expected, ok := want[key]
		h := metric.Histogram
		if !ok || len(labels) != 2 || h.GetSampleCount() != expected.count || h.GetSampleSum() != expected.seconds {
			t.Error("阶段耗时错误", key, h)
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Fatal("缺少指标", want)
	}
}
