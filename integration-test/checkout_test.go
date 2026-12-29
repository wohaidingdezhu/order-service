package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"order-service/internal/entity"
	shopdb "order-service/internal/repo/persistent/checkout"
)

const basket = `{"items":[{"sku":"GO-MUG","quantity":2},{"sku":"GO-BOOK","quantity":1}],"coupon":"SAVE10"}`

func (l lab) checkout(user, path, key, body string) *httptest.ResponseRecorder {
	method := "POST"
	if key == "" && (path == "" || strings.HasPrefix(path, "?")) {
		method = "GET"
	}
	r := httptest.NewRequest(method, "/v2/orders"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+l.access[user])
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	l.router.ServeHTTP(w, r)
	return w
}

// 独立核对库存、流水和事件数。不能只检查支付响应返回 200。
func (l lab) reconcile(t *testing.T, book, mug, logs, events int) {
	t.Helper()
	var got [4]int
	err := l.db.QueryRow(t.Context(), `SELECT
        (SELECT stock FROM products WHERE sku='GO-BOOK'),
        (SELECT stock FROM products WHERE sku='GO-MUG'),
        (SELECT count(*) FROM inventory_log),
        (SELECT count(*) FROM order_outbox)`).Scan(&got[0], &got[1], &got[2], &got[3])
	if err != nil || got != [4]int{book, mug, logs, events} {
		t.Fatalf("book, mug, log, outbox = %v err=%v", got, err)
	}
}

func TestConcurrentBasket(t *testing.T) {
	l := setup(t)
	// 排序后先扣书再扣杯。杯子库存不足时，书的变动必须一起回滚。
	expect(t, l.checkout("a", "", "k", strings.Replace(basket, "quantity\":2", "quantity\":9", 1)), 409)
	l.reconcile(t, 10, 5, 0, 0)
	created := 0
	var o entity.Checkout
	for _, w := range burst(12, func(int) *httptest.ResponseRecorder { return l.checkout("a", "", "k", basket) }) {
		if w.Code == 201 {
			created++
		} else {
			expect(t, w, 200)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil || o.Total != 10880 || len(o.Items) != 2 || o.Status != "pending" {
			t.Fatalf("checkout %+v err=%v", o, err)
		}
	}
	if created != 1 {
		t.Fatal(created)
	}
	l.reconcile(t, 9, 3, 2, 1)
	path := fmt.Sprintf("/%d/", o.ID)
	expect(t, l.checkout("b", path+"pay", "", ""), 404)
	expect(t, l.checkout("a", "", "k", strings.Replace(basket, "SAVE10", "", 1)), 409)
	expect(t, l.checkout("a", path+"ship", "", ""), 403)
	for _, w := range burst(8, func(int) *httptest.ResponseRecorder { return l.checkout("a", path+"pay", "", "") }) {
		expect(t, w, 200)
	}
	l.reconcile(t, 9, 3, 2, 2)
	for _, action := range []string{"ship", "pay", "receive", "return", "refund", "refund"} {
		expect(t, l.checkout(operator(action), path+action, "", ""), 200)
	}
	l.reconcile(t, 10, 5, 4, 6)
	if !strings.Contains(string(expect(t, l.checkout("a", "", "", ""), 200)), `"status":"refunded"`) {
		t.Fatal("missing refund")
	}
	if strings.Contains(string(expect(t, l.checkout("b", "", "", ""), 200)), `"status":"refunded"`) {
		t.Fatal("unexpected order")
	}
}

func TestExpireAndCancel(t *testing.T) {
	for _, mode := range []string{"expire", "late-pay", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			l := setup(t)
			var o entity.Checkout
			if err := json.Unmarshal(expect(t, l.checkout("a", "", "key", basket), 201), &o); err != nil {
				t.Fatal(err)
			}
			path := fmt.Sprintf("/%d/", o.ID)
			if mode != "cancel" {
				if _, err := l.db.Exec(t.Context(), "UPDATE checkouts SET expires_at=now()-interval '1 second'"); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "cancel":
				expect(t, l.checkout("a", path+"cancel", "", ""), 200)
				expect(t, l.checkout("a", path+"cancel", "", ""), 200)
			case "late-pay":
				data := expect(t, l.checkout("a", path+"pay", "", ""), 200)
				if !strings.Contains(string(data), `"expired"`) {
					t.Fatal(string(data))
				}
			}
			s := shopdb.Store{DB: l.db}
			for range 2 {
				if err := s.Expire(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			l.reconcile(t, 10, 5, 4, 2)
		})
	}
}

// 验证教学页面中的例子。客户端不能改价，交换商品顺序重试不能多下一单。
func TestCheckoutValidationAndReplay(t *testing.T) {
	l := setup(t)
	expect(t, l.checkout("", "", "first", basket), 401)
	for _, invalid := range []string{
		strings.Replace(basket, `"quantity":2`, `"quantity":2,"price":1`, 1),
		strings.Replace(basket, "GO-MUG", "GO-BOOK", 1),
		strings.Replace(basket, "SAVE10", "SAVE100", 1),
		`{"items":[{"sku":"GO-MUG","quantity":1}],"coupon":"SAVE10"}`,
	} {
		expect(t, l.checkout("a", "", "first", invalid), 400)
	}
	l.reconcile(t, 10, 5, 0, 0)
	original := expect(t, l.checkout("a", "", "first", basket), 201)
	if _, err := l.db.Exec(t.Context(), "UPDATE products SET price_cents=price_cents+100"); err != nil {
		t.Fatal(err)
	}
	reordered := `{"items":[{"sku":"GO-BOOK","quantity":1},{"sku":"GO-MUG","quantity":2}],"coupon":"SAVE10"}`
	retry := expect(t, l.checkout("a", "", "first", reordered), 200)
	if string(original) != string(retry) {
		t.Fatalf("重试必须返回原价格快照 %s", retry)
	}
	l.reconcile(t, 9, 3, 2, 1)
}

func TestCheckoutPagination(t *testing.T) {
	l := setup(t)
	for i := 0; i < 4; i++ {
		expect(t, l.checkout("a", "", fmt.Sprint(i), `{"items":[{"sku":"GO-BOOK","quantity":1}]}`), 201)
	}
	expect(t, l.checkout("b", "", "other", basket), 201)
	expect(t, l.checkout("a", "/2/pay", "", ""), 200)
	get := func(q string) entity.CheckoutPage {
		var page entity.CheckoutPage
		if err := json.Unmarshal(expect(t, l.checkout("a", q, "", ""), 200), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := get("?limit=2")
	last := get(fmt.Sprintf("?limit=2&before=%d", first.Next))
	if first.Next != 3 || len(last.Items) != 2 || last.Next != 0 || last.Items[0].ID != 2 {
		t.Fatalf("首尾游标错误 %+v %+v", first, last)
	}
	paid := get("?status=paid&limit=1")
	if paid.Counts["pending"] != 3 || paid.Counts["paid"] != 1 || len(paid.Items) != 1 || paid.Items[0].ID != 2 || len(paid.Items[0].Events) != 2 {
		t.Fatalf("状态计数或事件错误 %+v", paid)
	}
	for _, q := range []string{"?status=bad", "?limit=0", "?limit=51", "?before=-1"} {
		expect(t, l.checkout("a", q, "", ""), 400)
	}
}
