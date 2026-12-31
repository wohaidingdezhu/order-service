package v1

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"order-service/internal/entity"
	"order-service/internal/usecase/order"
)

func TestGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := New(order.New(nil), func(context.Context) error { return errors.New("db unavailable") }, map[string]string{"alice": "test-token"}, nil, nil, nil)
	for _, tc := range []struct {
		name, method, path, token, body string
		status                          int
	}{
		{"alive", "GET", "/livez", "", "", 200},
		{"unready", "GET", "/readyz", "", "", 503},
		{"anonymous", "GET", "/v1/orders", "", "", 401},
		{"bad id", "GET", "/v1/orders/0", "test-token", "", 400},
		{"bad cursor", "GET", "/v1/orders?before=x", "test-token", "", 400},
		{"price injection", "POST", "/v1/orders", "test-token", `{"sku":"GO-BOOK","quantity":1,"price":1}`, 400},
		{"two objects", "POST", "/v1/orders", "test-token", `{"sku":"GO-BOOK","quantity":1}{}`, 400},
		{"oversized", "POST", "/v1/orders", "test-token", strings.Repeat(" ", 4097) + "{}", 413},
		{"no key", "POST", "/v1/orders", "test-token", `{"sku":"GO-BOOK","quantity":1}`, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+tc.token)
			r.Header.Set("Content-Type", "application/json")
			if tc.name != "no key" {
				r.Header.Set("Idempotency-Key", "k")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("X-Request-ID") == "" {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCheckoutBusy(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v2/orders", nil)
	c.Set("request_id", "queue-test")
	respondError(c, entity.ErrCheckoutBusy)
	if w.Code != 503 || w.Header().Get("Retry-After") != "1" || !strings.Contains(w.Body.String(), `"code":"checkout_busy"`) || !strings.Contains(w.Body.String(), "queue-test") {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
}
