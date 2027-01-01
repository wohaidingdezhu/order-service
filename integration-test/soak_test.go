package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/infrastructure/monitor"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

// 每个执行者先创建订单再取消。使用环回 TCP 和独立 schema，不能传入外部压测地址。
const workers = 12

type reading struct {
	Phase       string  `json:"phase"`
	Orders      int     `json:"orders"`
	Seconds     float64 `json:"seconds"`
	RPS         float64 `json:"rps"`
	P50         float64 `json:"p50"`
	P95         float64 `json:"p95"`
	P99         float64 `json:"p99"`
	Waiting     float64 `json:"waiting"`
	Connections float64 `json:"connections"`
	Locks       int     `json:"locks"`
}

func rounded(x float64) float64 { return math.Round(100*x) / 100 }

func TestSustainedCheckout(t *testing.T) {
	raw := os.Getenv("SOAK_SECONDS")
	if raw == "" {
		t.Skip("make soak")
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 2 || seconds > 60 {
		t.Fatal("每阶段允许 2 至 60 秒")
	}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(old)
	l := setup(t)
	if _, err = l.db.Exec(t.Context(), "UPDATE products SET stock=50 WHERE sku='GO-MUG'"); err != nil {
		t.Fatal(err)
	}
	shop := &checkout.Service{Repository: shopdb.Store{DB: l.db}}
	metrics := monitor.New(l.db, shop, nil)
	l.router = v1.New(order.New(persistent.New(l.db)), l.db.Ping, accounts, shop, nil, nil, metrics.Middleware)
	l.login(t)
	server := httptest.NewServer(l.router)
	defer server.Close()
	client := server.Client()
	client.Timeout = 6 * time.Second
	var report []reading
	total := 0
	for _, phase := range []string{"normal", "locked", "recovery"} {
		r := runStage(t, l, shop, client, server.URL, phase, time.Duration(seconds)*time.Second)
		report = append(report, r)
		total += r.Orders
		l.reconcile(t, 10, 50, total*2, total*2)
		var cancelled int
		if err = l.db.QueryRow(t.Context(), "SELECT count(*) FROM checkouts WHERE status='cancelled'").Scan(&cancelled); err != nil || cancelled != total {
			t.Fatal("取消订单对账失败", cancelled, err)
		}
		t.Logf("%s 请求/秒 %.2f 建单 P95 %.2f ms 成交后取消 %d 笔", phase, r.RPS, r.P95, r.Orders)
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("../bin/soak.json", append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func runStage(t *testing.T, l lab, shop *checkout.Service, client *http.Client, base, phase string, d time.Duration) reading {
	t.Helper()
	var wg, background sync.WaitGroup
	samples := make([][]time.Duration, workers)
	var n, waiting, used, locks int
	stop := make(chan struct{})
	background.Add(1)
	go func() {
		defer background.Done()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				_, w := shop.AdmissionStats()
				waiting += w
				used += int(l.db.Stat().AcquiredConns())
				n++
			}
		}
	}()
	// 故障仅作用于本轮测试 schema。持锁 65ms 后释放，间隔 95ms 再执行。
	if phase == "locked" {
		background.Add(1)
		go func() {
			defer background.Done()
			for {
				err := pgx.BeginFunc(t.Context(), l.db, func(tx pgx.Tx) error {
					if _, err := tx.Exec(t.Context(), "SELECT stock FROM products WHERE sku='GO-MUG' FOR UPDATE"); err != nil {
						return err
					}
					locks++
					select {
					case <-stop:
					case <-time.After(65 * time.Millisecond):
					}
					return nil
				})
				if err != nil {
					t.Error(err)
					return
				}
				select {
				case <-stop:
					return
				case <-time.After(95 * time.Millisecond):
				}
			}
		}()
	}
	start := time.Now()
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token := l.access[[]string{"a", "b"}[i%2]]
			for j := 0; time.Since(start) < d; j++ {
				begin := time.Now()
				id, err := sendSoak(t.Context(), client, base, token, fmt.Sprintf("%s-%d-%d", phase, i, j), 0)
				if err != nil {
					t.Error(err)
					return
				}
				samples[i] = append(samples[i], time.Since(begin))
				if _, err = sendSoak(t.Context(), client, base, token, "", id); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	close(stop)
	background.Wait()
	if t.Failed() || n == 0 || phase == "locked" && locks == 0 {
		t.Fatal("本轮数据不完整")
	}
	costs := slices.Concat(samples...)
	slices.Sort(costs)
	if len(costs) == 0 {
		t.Fatal("没有成功请求")
	}
	pct := func(p int) float64 { return rounded(float64(costs[(len(costs)*p+99)/100-1]) / 1e6) }
	return reading{phase, len(costs), rounded(elapsed), rounded(float64(2*len(costs)) / elapsed), pct(50), pct(95), pct(99), rounded(float64(waiting) / float64(n)), rounded(float64(used) / float64(n)), locks}
}

func sendSoak(ctx context.Context, client *http.Client, base, token, key string, id int64) (int64, error) {
	url := base + "/v2/orders"
	body := `{"items":[{"sku":"GO-MUG","quantity":1}]}`
	want := 201
	if id > 0 {
		url += fmt.Sprintf("/%d/cancel", id)
		body = ""
		want = 200
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	var o struct {
		ID int64 `json:"id"`
	}
	if err = json.NewDecoder(res.Body).Decode(&o); err != nil {
		return 0, err
	}
	if res.StatusCode != want || o.ID <= 0 || id > 0 && id != o.ID {
		return 0, fmt.Errorf("订单响应异常 HTTP %d", res.StatusCode)
	}
	return o.ID, nil
}
