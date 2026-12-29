package integration_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"order-service/internal/entity"
	"order-service/internal/session"
)

var accounts = map[string]string{"alice": "a", "bob": "b", "merchant": "m", "support": "s"}

func operator(action string) string {
	switch action {
	case "ship":
		return "m"
	case "refund":
		return "s"
	}
	return "a"
}

func (l lab) auth(method, path, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/v2/"+path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	// 证明身份和角色不受浏览器提交的自定义头影响。
	r.Header.Set("X-Role", "merchant")
	w := httptest.NewRecorder()
	l.router.ServeHTTP(w, r)
	return w
}

func readPair(t *testing.T, w *httptest.ResponseRecorder, code int) session.Pair {
	t.Helper()
	if w.Code != code {
		t.Fatalf("会话接口状态 %d，期望 %d", w.Code, code)
	}
	var p session.Pair
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Access == "" || p.Refresh == "" {
		t.Fatal("未返回完整会话")
	}
	return p
}

func (l *lab) login(t *testing.T) {
	l.access = map[string]string{}
	for _, u := range accounts {
		l.access[u] = readPair(t, l.auth("POST", "session", u), 201).Access
	}
}

func TestSessionHTTP(t *testing.T) {
	l := setup(t)
	expect(t, l.auth("POST", "session", "invalid"), 401)
	expect(t, l.auth("GET", "orders", "a"), 401)
	one := readPair(t, l.auth("POST", "session", "a"), 201)
	if one.Role != "buyer" {
		t.Fatal("角色错误")
	}
	two := readPair(t, l.auth("POST", "session/refresh", one.Refresh), 200)
	expect(t, l.auth("POST", "session/refresh", one.Refresh), 401)
	expect(t, l.auth("GET", "orders", one.Access), 401)
	expect(t, l.auth("GET", "orders", two.Access), 200)
	expect(t, l.auth("DELETE", "session", two.Access), 204)
	expect(t, l.auth("POST", "session/refresh", two.Refresh), 401)
	expect(t, l.auth("GET", "orders", two.Access), 401)
	expect(t, l.checkout("a", "", "", ""), 200)
}

func TestRoleIsolation(t *testing.T) {
	l := setup(t)
	expect(t, l.checkout("a", "", "k", basket), 201)
	expect(t, l.checkout("a", "/1/pay", "", ""), 200)
	expect(t, l.call("m", "GET", "/orders", "", ""), 403)
	expect(t, l.checkout("s", "", "k", basket), 403)
	expect(t, l.auth("GET", "tasks", l.access["a"]), 403)
	expect(t, l.checkout("m", "", "", ""), 403)
	for _, u := range []string{"a", "b", "s"} {
		expect(t, l.auth("POST", "orders/1/ship", l.access[u]), 403)
	}
	l.reconcile(t, 9, 3, 2, 2)
	tasks := string(expect(t, l.auth("GET", "tasks", l.access["m"]), 200))
	if !strings.Contains(tasks, `"status":"paid"`) || strings.Contains(tasks, "alice") || strings.Contains(tasks, "SAVE10") {
		t.Fatal("工作台字段错误")
	}
	if strings.Contains(string(expect(t, l.auth("GET", "tasks", l.access["s"]), 200)), `"id":`) {
		t.Fatal("客服看到了商户任务")
	}
	for range 2 {
		expect(t, l.checkout("m", "/1/ship", "", ""), 200)
	}
	expect(t, l.checkout("b", "/1/receive", "", ""), 404)
	expect(t, l.checkout("a", "/1/receive", "", ""), 200)
	expect(t, l.checkout("a", "/1/return", "", ""), 200)
	for _, u := range []string{"a", "b", "m"} {
		expect(t, l.checkout(u, "/1/refund", "", ""), 403)
	}
	l.reconcile(t, 9, 3, 2, 5)
	for _, w := range burst(8, func(int) *httptest.ResponseRecorder { return l.checkout("s", "/1/refund", "", "") }) {
		expect(t, w, 200)
	}
	l.reconcile(t, 10, 5, 4, 6)
	rows := string(expect(t, l.checkout("a", "", "", ""), 200))
	for _, role := range []string{"merchant", "support", "buyer"} {
		if !strings.Contains(rows, `"actor_role":"`+role+`"`) {
			t.Fatal("订单记录缺少操作角色", role)
		}
	}
}

// 用足够多的待办复现第 25 笔无法通过工作台入口处理的问题。
func TestTaskCursorAndLookup(t *testing.T) {
	l := setup(t)
	_, err := l.db.Exec(t.Context(), `INSERT INTO checkouts(owner_id,request_key,items,coupon,total_cents,status)
        SELECT 'alice',i::text,'[]','','100',CASE WHEN i=26 THEN 'returning' ELSE 'paid' END
        FROM generate_series(1,26) AS series(i) ORDER BY series.i`)
	if err != nil {
		t.Fatal(err)
	}
	read := func(u, q string) entity.TaskPage {
		t.Helper()
		var page entity.TaskPage
		body := expect(t, l.auth("GET", "tasks"+q, l.access[u]), 200)
		if err := json.Unmarshal(body, &page); err != nil || page.Items == nil {
			t.Fatalf("响应错误 %v", err)
		}
		return page
	}
	a := read("m", "")
	if len(a.Items) != 20 || a.Next != 20 || a.Items[0].ID != 1 {
		t.Fatalf("第一页错误，结果数 %d，下一页游标 %d", len(a.Items), a.Next)
	}
	// 处理前页任务后，未处理的下一页不能因结果集缩短而漏单。
	expect(t, l.checkout("m", "/1/ship", "", ""), 200)
	b := read("m", "?after=20&limit=5")
	if len(b.Items) != 5 || b.Items[0].ID != 21 || b.Next != 0 {
		t.Fatal("游标跳行或产生多余空页")
	}
	if got := read("m", "?id=25"); len(got.Items) != 1 || got.Items[0].ID != 25 {
		t.Fatal("无法直达第 25 笔")
	}
	if len(read("s", "?id=25").Items) != 0 || len(read("m", "?id=26").Items) != 0 || len(read("s", "?id=26").Items) != 1 {
		t.Fatal("按编号查询越过角色范围")
	}
	if len(read("m", "?id=1").Items) != 0 {
		t.Fatal("已处理任务仍可见")
	}
	expect(t, l.auth("GET", "tasks?id=25", l.access["a"]), 403)
	for _, query := range []string{"id=", "id=0", "id=-1", "id=25&id=26", "after=0&id=1", "limit=0", "limit=51", "after=abc", "status=paid", "id=9223372036854775808"} {
		expect(t, l.auth("GET", "tasks?"+query, l.access["m"]), 400)
	}
}
