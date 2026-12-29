package integration_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"order-service/internal/usecase/assistant"
)

func TestAssistantStream(t *testing.T) {
	l := setup(t)
	expect(t, l.checkout("a", "", "k", basket), 201)
	run := func(u, body string, status int) []assistant.Event {
		t.Helper()
		r := httptest.NewRequest("POST", "/v2/assistant/stream", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+l.access[u])
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		l.router.ServeHTTP(w, r)
		data := expect(t, w, status)
		if status != 200 {
			return nil
		}
		if !w.Flushed || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
			t.Fatal("未刷新事件流")
		}
		var events []assistant.Event
		for _, frame := range strings.Split(strings.TrimSpace(string(data)), "\n\n") {
			var e assistant.Event
			if err := json.Unmarshal([]byte(strings.TrimPrefix(frame, "data: ")), &e); err != nil {
				t.Fatal(err)
			}
			events = append(events, e)
		}
		return events
	}
	const guide = `{"intent":"guide","question":"满减券怎么用"}`
	run("s", guide, 403)
	for _, body := range []string{`{"intent":"guide","question":"   "}`, `{"intent":"guide","topic":"unknown"}`, `{"intent":"guide","topic":"points","question":"退款"}`, `{"intent":"guide","owner":"bob"}`, `{"intent":"pending","question":"支付"}`, `{"intent":"guide","question":"` + strings.Repeat("问", 121) + `"}`} {
		run("a", body, 400)
	}
	if got := run("a", guide, 200); len(got) != 3 || got[1].Topic != "coupon" || !strings.Contains(got[1].Text, "SAVE10") {
		t.Fatal(got)
	}
	if got := run("a", `{"intent":"guide","topic":"coupon"}`, 200); len(got) != 3 || !strings.Contains(got[1].Text, "108.80") {
		t.Fatal(got)
	}
	if got := run("a", `{"intent":"guide","question":"商品列表为什么显示旧数量？"}`, 200); len(got) != 3 || got[1].Topic != "cache" || !strings.Contains(got[1].Trace, "BM25") || got[2].Kind != "done" {
		t.Fatal(got)
	}
	const overview = `{"intent":"overview","sku":"GO-MUG"}`
	run("", overview, 401)
	run("s", overview, 403)
	run("m", overview, 403)
	run("a", `{"intent":"pending","owner":"bob"}`, 400)
	run("a", `{"intent":"refund"}`, 400)
	events := run("a", overview, 200)
	if len(events) != 5 || events[0].Kind != "tool" || !strings.Contains(events[1].Text, "3 件") || events[2].Kind != "tool" || !strings.Contains(events[3].Text, "108.80") || events[4].Kind != "done" {
		t.Fatalf("工具结果不符 %+v", events)
	}
	const pending = `{"intent":"pending"}`
	if got := run("b", pending, 200); len(got) != 3 || !strings.Contains(got[1].Text, "0 笔") {
		t.Fatal("跨账号读取")
	}
	if got := run("a", `{"intent":"pay"}`, 200); len(got) != 1 || got[0].Kind != "denied" {
		t.Fatal("助手应拒绝支付")
	}
	l.reconcile(t, 9, 3, 2, 1)
	if _, err := l.db.Exec(t.Context(), `UPDATE checkouts SET expires_at=now()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if got := run("a", pending, 200); len(got) != 3 || !strings.Contains(got[1].Text, "0 笔") {
		t.Fatal("过期订单仍然计入汇总")
	}
}
