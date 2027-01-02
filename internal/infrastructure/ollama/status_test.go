package ollama

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeModel(t *testing.T) {
	for _, tc := range []struct {
		body string
		code int
		ok   bool
	}{
		{`{"models":[{"name":"other"},{"name":"qwen2.5:0.5b"}]}`, 200, true},
		{`{"models":[{"name":"qwen3-embedding:0.6b"}]}`, 200, false},
		{`{"models":[{"name":"qwen2.5:0.5b"}]}`, 503, false},
		{`not json`, 200, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/tags" || r.Method != "GET" || r.Header.Get("Authorization") != "" {
				t.Error("探测发送了额外请求或凭证")
			}
			w.WriteHeader(tc.code)
			io.WriteString(w, tc.body)
		}))
		result := hasModel(t.Context(), server.URL)
		server.Close()
		if result != tc.ok {
			t.Error(tc.code, tc.body, result)
		}
	}
}
