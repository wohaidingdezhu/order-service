package integration_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"order-service/internal/entity"
)

// 从同一条起跑线发出一波请求。计时包含 Gin、JWT、连接池排队和真实 SQL，不包含网络与建表。
func measureWave(t *testing.T, n int, send func(int) *httptest.ResponseRecorder, want map[int]int) {
	t.Helper()
	var ready, finished sync.WaitGroup
	ready.Add(n)
	finished.Add(n)
	start := make(chan struct{})
	costs := make([]time.Duration, n)
	responses := make([]*httptest.ResponseRecorder, n)
	for i := range n {
		go func() {
			defer finished.Done()
			ready.Done()
			<-start
			begin := time.Now()
			responses[i] = send(i)
			costs[i] = time.Since(begin)
		}()
	}
	ready.Wait()
	begin := time.Now()
	close(start)
	finished.Wait()
	elapsed := time.Since(begin)
	got := map[int]int{}
	for _, w := range responses {
		got[w.Code]++
		if w.Code == 409 && !strings.Contains(w.Body.String(), "out_of_stock") && !strings.Contains(w.Body.String(), "checkpoint_changed") {
			t.Fatalf("意外冲突 %s", w.Body.String())
		}
	}
	slices.Sort(costs)
	// 最近秩百分位。统计全部响应，包含库存不足或检查点冲突的请求。
	pct := func(percent int) float64 { return float64(costs[(n*percent+99)/100-1]) / float64(time.Millisecond) }
	t.Logf("wave n=%d elapsed_ms=%.2f p50_ms=%.2f p95_ms=%.2f p99_ms=%.2f status=%v", n, float64(elapsed)/float64(time.Millisecond), pct(50), pct(95), pct(99), got)
	for code, count := range want {
		if got[code] != count {
			t.Fatalf("状态分布 %v，预期 %v", got, want)
		}
	}
}

func TestContention(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("make load-test")
	}
	n := 32
	if raw := os.Getenv("WAVE_SIZE"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 2 || value > 512 {
			t.Fatal("WAVE_SIZE 取值范围为 2 到 512")
		}
		n = value
	}
	// 只在本组串行测试中关闭逐请求日志，避免终端输出干扰读数。
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(old)
	t.Run("last_item", func(t *testing.T) {
		l := setup(t)
		if _, err := l.db.Exec(t.Context(), "UPDATE products SET stock=1 WHERE sku='GO-MUG'"); err != nil {
			t.Fatal(err)
		}
		measureWave(t, n, func(i int) *httptest.ResponseRecorder {
			return l.checkout([]string{"a", "b"}[i%2], "", fmt.Sprintf("key-%d", i), `{"items":[{"sku":"GO-MUG","quantity":1}]}`)
		}, map[int]int{201: 1, 409: n - 1})
		l.reconcile(t, 10, 0, 1, 1)
		var attempts, count int
		if err := l.db.QueryRow(t.Context(), "SELECT last_value,(SELECT count(*) FROM checkouts) FROM checkouts_id_seq").Scan(&attempts, &count); err != nil || count != 1 {
			t.Fatal(err, count)
		}
		t.Logf("allocated_ids=%d orders=%d", attempts, count)
		if attempts != 1 {
			t.Fatal("售罄请求仍尝试插入订单")
		}
	})
	t.Run("same_key", func(t *testing.T) {
		l := setup(t)
		measureWave(t, n, func(int) *httptest.ResponseRecorder { return l.checkout("a", "", "same", basket) }, map[int]int{201: 1, 200: n - 1})
		l.reconcile(t, 9, 3, 2, 1)
	})
	t.Run("step", func(t *testing.T) {
		l := setup(t)
		var calls atomic.Int32
		l.restartAgent(t, func(ctx context.Context, _ string, _ []string, allowed []string) (entity.ToolChoice, error) {
			calls.Add(1)
			// 控制耗时，只度量调用放大，不依赖下载模型或机器推理速度。
			select {
			case <-ctx.Done():
				return entity.ToolChoice{}, ctx.Err()
			case <-time.After(100 * time.Millisecond):
				return entity.ToolChoice{Tool: allowed[0]}, nil
			}
		})
		expect(t, l.checkout("a", "", "test", basket), 201)
		expect(t, l.runRequest("a", "", `{"order_id":1}`), 200)
		measureWave(t, n, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "/1/step", `{"version":0}`) }, map[int]int{200: 1, 409: n - 1})
		t.Logf("planner_calls=%d", calls.Load())
		if calls.Load() != 1 {
			t.Fatal("同一版本重复规划")
		}
		l.advance(t, 1, "step", 1)
		l.advance(t, 1, "step", 2)
		t.Run("approve", func(t *testing.T) {
			measureWave(t, n, func(int) *httptest.ResponseRecorder { return l.runRequest("a", "/1/approve", `{"version":3}`) }, map[int]int{200: n})
			l.reconcile(t, 10, 5, 4, 2)
		})
	})
}
