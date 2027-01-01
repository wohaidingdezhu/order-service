package integration_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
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

// 同一请求的时间必须成对保留。两个阶段各自的 P95 可能来自不同请求，不能相加。
type split struct {
	Percentile int     `json:"percentile"`
	Admission  float64 `json:"admissionMS"`
	Repository float64 `json:"repositoryMS"`
}

type attemptLog struct {
	mu    sync.Mutex
	pairs []checkout.Attempt
}

func (l *attemptLog) record(a checkout.Attempt) {
	if a.Err != nil || !a.Admitted {
		return
	}
	l.mu.Lock()
	l.pairs = append(l.pairs, a)
	l.mu.Unlock()
}

// 只在该阶段所有请求返回后汇总，发布三个分位点对应的匿名样本，不保存业务标识。
func (l *attemptLog) summarize(t *testing.T, n int) []split {
	t.Helper()
	l.mu.Lock()
	pairs := l.pairs
	l.pairs = nil
	l.mu.Unlock()
	if n == 0 || len(pairs) != n {
		t.Fatalf("执行样本 %d，成功建单 %d", len(pairs), n)
	}
	slices.SortFunc(pairs, func(a, b checkout.Attempt) int {
		return cmp.Compare(a.Admission+a.Repository, b.Admission+b.Repository)
	})
	var rows []split
	for _, p := range []int{50, 95, 99} {
		a := pairs[(n*p+99)/100-1]
		rows = append(rows, split{p, rounded(float64(a.Admission) / 1e6), rounded(float64(a.Repository) / 1e6)})
	}
	return rows
}

type reading struct {
	Breakdown     []split `json:"breakdown"`
	Phase         string  `json:"phase"`
	Orders        int     `json:"orders"`
	Seconds       float64 `json:"seconds"`
	RPS           float64 `json:"rps"`
	P50           float64 `json:"p50"`
	P95           float64 `json:"p95"`
	P99           float64 `json:"p99"`
	Waiting       float64 `json:"waiting"`
	Connections   float64 `json:"connections"`
	HeapMiB       float64 `json:"heapMiB"`
	GC            uint32  `json:"gc"`
	PoolWaitMS    float64 `json:"poolWaitMS"`
	EmptyAcquires int64   `json:"emptyAcquires"`
	Locks         int     `json:"locks"`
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
	var attempts attemptLog
	shop := &checkout.Service{Repository: shopdb.Store{DB: l.db}, OnAttempt: attempts.record}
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
		r.Breakdown = attempts.summarize(t, r.Orders)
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
	// 只在阶段边界读取运行时统计，避免在请求热路径里频繁暂停所有协程。
	// 这里统计整个测试进程，包含本机 HTTP 客户端、服务端和采样器。
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	pool := l.db.Stat()
	var wg, background sync.WaitGroup
	// 每个执行者独占一个切片下标，主协程在 Wait 后才读取，无需在 append 周围加锁。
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
	// 先等所有买家把最后一笔订单取消，再关闭广播通道。close 只能由一个所有者调用。
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	close(stop)
	background.Wait()
	latest := l.db.Stat()
	runtime.ReadMemStats(&after)
	if t.Failed() || n == 0 || phase == "locked" && locks == 0 {
		t.Fatal("本轮数据不完整")
	}
	costs := slices.Concat(samples...)
	slices.Sort(costs)
	if len(costs) == 0 {
		t.Fatal("没有成功请求")
	}
	pct := func(p int) float64 { return rounded(float64(costs[(len(costs)*p+99)/100-1]) / 1e6) }
	// 空池等待是所有成功借连接者累计的时长，多人同时等时可能超过墙钟时间。
	return reading{
		Phase: phase, Orders: len(costs), Seconds: rounded(elapsed),
		RPS: rounded(float64(2*len(costs)) / elapsed), P50: pct(50), P95: pct(95), P99: pct(99),
		Waiting: rounded(float64(waiting) / float64(n)), Connections: rounded(float64(used) / float64(n)), Locks: locks,
		HeapMiB: rounded(float64(after.HeapAlloc) / (1 << 20)), GC: after.NumGC - before.NumGC,
		PoolWaitMS:    rounded(float64(latest.EmptyAcquireWaitTime()-pool.EmptyAcquireWaitTime()) / 1e6),
		EmptyAcquires: latest.EmptyAcquireCount() - pool.EmptyAcquireCount(),
	}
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

// 极端反例中，排队最慢和仓储最慢分别落在两笔订单。错误地叠加 P95 会得到 190 ms。
func TestPairedPercentiles(t *testing.T) {
	var l attemptLog
	for _, row := range [][2]time.Duration{{1, 90}, {100, 1}, {3, 4}} {
		l.record(checkout.Attempt{Admitted: true, Admission: row[0] * time.Millisecond, Repository: row[1] * time.Millisecond})
	}
	l.record(checkout.Attempt{Err: context.Canceled})
	got := l.summarize(t, 3)
	if !slices.Equal(got, []split{{50, 1, 90}, {95, 100, 1}, {99, 100, 1}}) || len(l.pairs) != 0 {
		t.Fatalf("分位样本串单或跨阶段残留 %v", got)
	}
}
