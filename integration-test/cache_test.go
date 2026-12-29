package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	"order-service/internal/infrastructure/catalog"
	"order-service/internal/repo"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

// 用真实 PostgreSQL 查询并计数。可在查询完成后暂时拦住返回值，复现慢查询覆盖新库存的问题。
type counted struct {
	repo.Orders
	loads   atomic.Int32
	started chan struct{}
	resume  chan struct{}
}

func (s *counted) Products(ctx context.Context) (repo.Catalog, error) {
	first := s.loads.Add(1) == 1
	result, err := s.Orders.Products(ctx)
	if first && s.started != nil {
		close(s.started)
		select {
		case <-s.resume:
		case <-ctx.Done():
			return repo.Catalog{}, ctx.Err()
		}
	}
	return result, err
}

func withCache(t *testing.T, addr string, delay bool) (lab, *counted, *catalog.Cache, shopdb.Store) {
	t.Helper()
	if addr == "" {
		t.Skip("运行 make cache-test 连接测试缓存")
	}
	l := setup(t)
	source := &counted{Orders: persistent.New(l.db)}
	if delay {
		source.started = make(chan struct{})
		source.resume = make(chan struct{})
	}
	cache := catalog.New(source, addr, os.Getenv("REDIS_PASSWORD"), "test:"+rand.Text())
	t.Cleanup(func() { cache.Close() })
	store := shopdb.Store{DB: l.db, Invalidate: cache.Invalidate}
	l.router = v1.New(order.New(cache), l.db.Ping, accounts, &checkout.Service{Repository: store}, nil, nil)
	l.login(t)
	return l, source, cache, store
}

func checkStock(t *testing.T, l lab, source string, want int) {
	t.Helper()
	w := l.call("a", "GET", "/products", "", "")
	var items []entity.Product
	if err := json.Unmarshal(expect(t, w, 200), &items); err != nil {
		t.Fatal(err)
	}
	if got := w.Header().Get("X-Catalog-Source"); got != source {
		t.Fatalf("期望 %s，得到 %s", source, got)
	}
	for _, p := range items {
		if p.SKU == "GO-BOOK" {
			if p.Stock != want {
				t.Fatalf("库存 %d，期望 %d", p.Stock, want)
			}
			return
		}
	}
	t.Fatal("未返回商品")
}

func TestRedisConcurrentReadAndInvalidation(t *testing.T) {
	l, s, _, store := withCache(t, os.Getenv("TEST_REDIS_ADDR"), false)
	replies := burst(32, func(int) *httptest.ResponseRecorder { return l.call("a", "GET", "/products", "", "") })
	for _, w := range replies {
		expect(t, w, 200)
	}
	if n := s.loads.Load(); n != 1 {
		t.Fatalf("32 次冷读应只回源一次，实际 %d", n)
	}
	checkStock(t, l, "HIT", 10)
	expect(t, l.call("a", "POST", "/orders", "first", buy), 201)
	checkStock(t, l, "MISS", 9)
	expect(t, l.call("a", "POST", "/orders/1/cancel", "", ""), 200)
	checkStock(t, l, "MISS", 10)
	var o entity.Checkout
	if err := json.Unmarshal(expect(t, l.checkout("a", "", "basket", basket), 201), &o); err != nil {
		t.Fatal(err)
	}
	checkStock(t, l, "MISS", 9)
	expect(t, l.checkout("a", "", "basket", basket), 200)
	checkStock(t, l, "HIT", 9)
	for _, act := range []string{"pay", "ship", "receive", "return", "refund"} {
		expect(t, l.checkout(operator(act), fmt.Sprintf("/%d/%s", o.ID, act), "", ""), 200)
	}
	checkStock(t, l, "MISS", 10)
	expect(t, l.checkout("a", "", "late", basket), 201)
	checkStock(t, l, "MISS", 9)
	if _, err := l.db.Exec(t.Context(), "UPDATE checkouts SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if err := store.Expire(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkStock(t, l, "MISS", 10)
}

func TestRedisSlowReader(t *testing.T) {
	l, s, c, _ := withCache(t, os.Getenv("TEST_REDIS_ADDR"), true)
	done := make(chan error, 1)
	go func() { _, err := c.Products(t.Context()); done <- err }()
	select {
	case <-s.started:
	case <-time.After(3 * time.Second):
		t.Fatal("没有回源")
	}
	// 旧请求已读到 10，写事务将库存改为 9 并使缓存失效。
	expect(t, l.checkout("a", "", "basket", basket), 201)
	checkStock(t, l, "MISS", 9)
	close(s.resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	checkStock(t, l, "HIT", 9)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Products(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("没有尊重请求取消")
	}
}

func TestRedisUnavailable(t *testing.T) {
	// 使用本机不可用端口，避免关闭其他用例正在访问的 Redis。
	l, _, _, _ := withCache(t, "127.0.0.1:0", false)
	checkStock(t, l, "BYPASS", 10)
	expect(t, l.checkout("a", "", "basket", basket), 201)
	checkStock(t, l, "BYPASS", 9)
	expect(t, l.checkout("a", "/1/cancel", "", ""), 200)
	checkStock(t, l, "BYPASS", 10)
}
