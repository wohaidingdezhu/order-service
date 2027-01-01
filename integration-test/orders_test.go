// Package integration_test 通过 Gin 入口和真实 PostgreSQL 验证事务结果，不模拟行锁。
package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
	"order-service/migrations"
)

type lab struct {
	db     *pgxpool.Pool
	router http.Handler
	access map[string]string
}

func setup(t *testing.T) lab {
	t.Helper()
	return setupWithTracer(t, nil)
}

func setupWithTracer(t *testing.T, tracer pgx.QueryTracer) lab {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("需要真实数据库，请运行 make integration")
	}
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	// 每个用例使用独立 schema。search_path 不包含 public，测试不读写开发订单。
	name := "order_test_" + strings.ToLower(rand.Text())
	schema := pgx.Identifier{name}.Sanitize()
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 12
	cfg.ConnConfig.Tracer = tracer
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err = db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	if err := migrations.Apply(ctx, db, true); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	handler := v1.New(order.New(persistent.New(db)), db.Ping, accounts, &checkout.Service{Repository: shopdb.Store{DB: db}}, nil, nil)
	l := lab{db: db, router: handler}
	l.login(t)
	return l
}

const buy = `{"sku":"GO-BOOK","quantity":1}`

func (l lab) call(token, method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/v1"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	l.router.ServeHTTP(w, r)
	return w
}

func expect(t *testing.T, w *httptest.ResponseRecorder, status int) []byte {
	t.Helper()
	if w.Code != status {
		t.Fatalf("want %d got %d %s", status, w.Code, w.Body.String())
	}
	return w.Body.Bytes()
}

func (l lab) check(t *testing.T, stock, count int) {
	t.Helper()
	var gotStock, gotCount int
	err := l.db.QueryRow(t.Context(), "SELECT stock,(SELECT count(*) FROM orders) FROM products WHERE sku='GO-BOOK'").Scan(&gotStock, &gotCount)
	if err != nil || gotStock != stock || gotCount != count {
		t.Fatalf("stock=%d orders=%d want %d/%d err=%v", gotStock, gotCount, stock, count, err)
	}
}

// 使用屏障让所有请求同时出发。只在主测试 goroutine 中调用 Fatal。
func burst(n int, send func(int) *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, n)
	for i := range n {
		go func() { <-start; results <- send(i) }()
	}
	close(start)
	replies := make([]*httptest.ResponseRecorder, n)
	for i := range replies {
		replies[i] = <-results
	}
	return replies
}

func TestConcurrentRetryAndCancel(t *testing.T) {
	l := setup(t)
	results := burst(32, func(int) *httptest.ResponseRecorder { return l.call("a", "POST", "/orders", "same", buy) })
	first := 0
	var id int64
	for _, w := range results {
		if w.Code == 201 {
			first++
		} else {
			expect(t, w, 200)
		}
		var o entity.Order
		if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil || o.ID <= 0 || (id != 0 && o.ID != id) || o.TotalCents != 5900 {
			t.Fatalf("order=%+v err=%v", o, err)
		}
		id = o.ID
	}
	if first != 1 {
		t.Fatalf("created %d orders", first)
	}
	l.check(t, 9, 1)
	if err := migrations.Apply(t.Context(), l.db, true); err != nil {
		t.Fatal(err)
	}
	l.check(t, 9, 1)
	path := fmt.Sprintf("/orders/%d/cancel", id)
	for _, w := range burst(16, func(int) *httptest.ResponseRecorder { return l.call("a", "POST", path, "", "") }) {
		expect(t, w, 200)
	}
	w := l.call("a", "POST", "/orders", "same", buy)
	if !strings.Contains(string(expect(t, w, 200)), `"status":"cancelled"`) {
		t.Fatal("已取消的订单被重新创建")
	}
	l.check(t, 10, 1)
}

func TestConcurrentStock(t *testing.T) {
	l := setup(t)
	results := burst(32, func(i int) *httptest.ResponseRecorder { return l.call("a", "POST", "/orders", fmt.Sprint(i), buy) })
	created := 0
	for _, w := range results {
		if w.Code == 201 {
			created++
			continue
		}
		if !strings.Contains(string(expect(t, w, 409)), "out_of_stock") {
			t.Fatalf("unexpected conflict %s", w.Body)
		}
	}
	if created != 10 {
		t.Fatalf("created %d, want 10", created)
	}
	l.check(t, 0, 10)
	t.Logf("32 个不同请求，成功 %d，库存不足 %d，剩余 0", created, len(results)-created)
}

func TestConfirmRacesCancel(t *testing.T) {
	l := setup(t)
	w := l.call("a", "POST", "/orders", "one", buy)
	expect(t, w, 201)
	path := w.Header().Get("Location")
	path = strings.TrimPrefix(path, "/v1")
	results := burst(2, func(i int) *httptest.ResponseRecorder {
		return l.call("a", "POST", path+[]string{"/cancel", "/confirm"}[i], "", "")
	})
	if results[0].Code == 409 {
		results[0], results[1] = results[1], results[0]
	}
	expect(t, results[0], 200)
	expect(t, results[1], 409)
	current := expect(t, l.call("a", "GET", path, "", ""), 200)
	if string(current) != results[0].Body.String() {
		t.Fatal("最终订单与成功响应不一致")
	}
	if strings.Contains(string(current), `"status":"confirmed"`) {
		l.check(t, 9, 1)
	} else {
		l.check(t, 10, 1)
	}
}

func TestIsolationRollbackAndPagination(t *testing.T) {
	l := setup(t)
	expect(t, l.call("a", "GET", "/products", "", ""), 200)
	expect(t, l.call("a", "POST", "/orders", "one", `{"sku":"MISSING","quantity":1}`), 404)
	expect(t, l.call("a", "POST", "/orders", "one", `{"sku":"GO-BOOK","quantity":11}`), 409)
	l.check(t, 10, 0)
	// 失败的事务不能占住幂等键。不同用户可以各自使用相同的键。
	w := l.call("a", "POST", "/orders", "one", buy)
	expect(t, w, 201)
	path := strings.TrimPrefix(w.Header().Get("Location"), "/v1")
	expect(t, l.call("b", "GET", path, "", ""), 404)
	expect(t, l.call("b", "POST", path+"/cancel", "", ""), 404)
	expect(t, l.call("b", "POST", "/orders", "one", buy), 201)
	expect(t, l.call("a", "POST", "/orders", "one", `{"sku":"GO-BOOK","quantity":2}`), 409)
	expect(t, l.call("a", "POST", path+"/confirm", "", ""), 200)
	expect(t, l.call("a", "POST", path+"/confirm", "", ""), 200)
	expect(t, l.call("a", "POST", path+"/cancel", "", ""), 409)
	expect(t, l.call("a", "POST", "/orders", "two", buy), 201)
	var page order.Page
	if err := json.Unmarshal(expect(t, l.call("a", "GET", "/orders?limit=1", "", ""), 200), &page); err != nil || len(page.Items) != 1 || page.NextBefore != page.Items[0].ID {
		t.Fatalf("page1=%+v err=%v", page, err)
	}
	next := fmt.Sprintf("/orders?limit=1&before=%d", page.NextBefore)
	var last order.Page
	if err := json.Unmarshal(expect(t, l.call("a", "GET", next, "", ""), 200), &last); err != nil || len(last.Items) != 1 || last.NextBefore != 0 || last.Items[0].Status != entity.Confirmed {
		t.Fatalf("page2=%+v err=%v", last, err)
	}
	l.check(t, 7, 3)
}

// 在临时库中故意让回补库存失败，验证前面已经执行的状态更新也会回滚。
func TestCancelRollback(t *testing.T) {
	l := setup(t)
	w := l.call("a", "POST", "/orders", "one", buy)
	expect(t, w, 201)
	path := strings.TrimPrefix(w.Header().Get("Location"), "/v1")
	if _, err := l.db.Exec(t.Context(), "ALTER TABLE products ADD CONSTRAINT test_ceiling CHECK (stock<=9)"); err != nil {
		t.Fatal(err)
	}
	body := expect(t, l.call("a", "POST", path+"/cancel", "", ""), 500)
	if strings.Contains(string(body), "test_ceiling") {
		t.Fatal("响应泄露数据库错误")
	}
	l.check(t, 9, 1)
	if !strings.Contains(string(expect(t, l.call("a", "GET", path, "", ""), 200)), `"status":"pending"`) {
		t.Fatal("取消失败后状态应回滚")
	}
	if _, err := l.db.Exec(t.Context(), "ALTER TABLE products DROP CONSTRAINT test_ceiling"); err != nil {
		t.Fatal(err)
	}
	expect(t, l.call("a", "POST", path+"/cancel", "", ""), 200)
	l.check(t, 10, 1)
}

func TestMigrationRoundTrip(t *testing.T) {
	l := setup(t)
	for _, filename := range []string{"006_flash", "005_agent", "004_roles", "003_delivery", "002_checkout", "001_orders"} {
		rollback, err := os.ReadFile("../migrations/" + filename + ".down.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = l.db.Exec(t.Context(), string(rollback)); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrations.Apply(t.Context(), l.db, true); err != nil {
		t.Fatal(err)
	}
	l.check(t, 10, 0)
}
