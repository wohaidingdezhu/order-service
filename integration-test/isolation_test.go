package integration_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// 故意锁住咖啡杯，观察只买书的用户能否在解锁前完成。全程共用同一个连接池。
func TestHotSKUIsolation(t *testing.T) {
	l := setup(t)
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(old)
	lock, err := l.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err = lock.Exec(t.Context(), "SELECT stock FROM products WHERE sku='GO-MUG' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	hot := make(chan []*httptest.ResponseRecorder, 1)
	go func() {
		hot <- burst(128, func(i int) *httptest.ResponseRecorder {
			return l.checkout("a", "", fmt.Sprintf("mug-%d", i), `{"items":[{"sku":"GO-MUG","quantity":1}]}`)
		})
	}()
	// 先等到至少三个请求借到连接，再给其余协程启动时间。
	deadline := time.Now().Add(2 * time.Second)
	for l.db.Stat().AcquiredConns() < 4 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	used := l.db.Stat().AcquiredConns()
	type result struct {
		w       *httptest.ResponseRecorder
		elapsed time.Duration
	}
	cold := make(chan result, 1)
	start := time.Now()
	go func() {
		w := l.checkout("b", "", "book", `{"items":[{"sku":"GO-BOOK","quantity":1}]}`)
		cold <- result{w, time.Since(start)}
	}()
	var book result
	// 测量模式固定再持锁 250ms。CI 只验证先后关系，给慢机器留出更宽的时间预算。
	if os.Getenv("MEASURE_ISOLATION") == "1" {
		time.Sleep(250 * time.Millisecond)
		select {
		case book = <-cold:
		default:
		}
	} else {
		select {
		case book = <-cold:
		case <-time.After(3 * time.Second):
		}
	}
	early := book.w != nil
	if err = lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !early {
		book = <-cold
	}
	elapsed := book.elapsed
	expect(t, book.w, 201)
	sold := 0
	for _, w := range <-hot {
		if w.Code == 201 {
			sold++
		} else {
			expect(t, w, 409)
		}
	}
	if sold != 5 {
		t.Errorf("杯子成交 %d 单", sold)
	}
	l.reconcile(t, 9, 0, 6, 6)
	t.Logf("pool_used=%d book_ms=%.2f before_unlock=%t mugs=%d", used, float64(elapsed)/float64(time.Millisecond), early, sold)
	if used != 4 || !early {
		t.Errorf("热点商品阻塞了独立订单或占用连接数异常")
	}
}

// TestCheckoutOverload 在真实订单入口验证队列边界。仅由 make isolation-test 运行，
// 让日常 CI 的正确性测试不依赖 600 次请求能否在 API 的 4 秒预算内完成。
func TestCheckoutOverload(t *testing.T) {
	if os.Getenv("MEASURE_ISOLATION") != "1" {
		t.Skip("make isolation-test")
	}
	l := setup(t)
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer slog.SetDefault(old)
	tx, err := l.db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(t.Context(), "SELECT stock FROM products WHERE sku='GO-MUG' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	const n = 600
	const rejected = n - 3 - 512
	const mug = `{"items":[{"sku":"GO-MUG","quantity":1}]}`
	type reply struct {
		key string
		w   *httptest.ResponseRecorder
	}
	results := make(chan reply, n)
	start := make(chan struct{})
	for i := range n {
		go func() {
			<-start
			key := fmt.Sprintf("overload-%d", i)
			results <- reply{key, l.checkout("a", "", key, mug)}
		}()
	}
	close(start)
	// 先保持行锁，确保队列无法提前排空。最先返回的只能是队列拒绝。
	var retryKey string
	for range rejected {
		r := <-results
		if r.w.Code != 503 || r.w.Header().Get("Retry-After") != "1" || !strings.Contains(r.w.Body.String(), `"code":"checkout_busy"`) {
			t.Fatalf("过载响应异常 %d %s", r.w.Code, r.w.Body)
		}
		retryKey = r.key
	}
	retryAt := time.Now().Add(time.Second)
	expect(t, l.checkout("b", "", "book", `{"items":[{"sku":"GO-BOOK","quantity":1}]}`), 201)
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	sold := 0
	for range n - rejected {
		r := <-results
		if r.w.Code == 201 {
			sold++
		} else if r.w.Code != 409 || !strings.Contains(r.w.Body.String(), "out_of_stock") {
			t.Fatalf("抢购响应异常 %d %s", r.w.Code, r.w.Body)
		}
	}
	if sold != 5 {
		t.Fatal("成交数异常", sold)
	}
	l.reconcile(t, 9, 0, 6, 6)
	// 模拟补货后用被拒绝的原键重试。同一意图应能建单且仅能成功创建一次。
	if _, err = l.db.Exec(t.Context(), "UPDATE products SET stock=1 WHERE sku='GO-MUG'"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(retryAt))
	expect(t, l.checkout("a", "", retryKey, mug), 201)
	expect(t, l.checkout("a", "", retryKey, mug), 200)
	l.reconcile(t, 9, 0, 7, 7)
	t.Logf("hot=%d busy=%d sold=%d out_of_stock=%d book=201 retry=201 replay=200", n, rejected, sold, n-rejected-sold)
}
