package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEmbedContract(t *testing.T) {
	valid := make([]float32, 1024)
	valid[0] = 1
	for _, tc := range []struct {
		name    string
		vectors [][]float32
		ok      bool
	}{
		{"归一化", [][]float32{valid}, true},
		{"向量缺失", nil, false},
		{"维度不对", [][]float32{{1}}, false},
		{"零向量", [][]float32{make([]float32, 1024)}, false},
		{"数量不对", [][]float32{valid, valid}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["model"] != EmbedModel || body["truncate"] != false || len(body) != 3 || r.Header.Get("Authorization") != "" {
					t.Error("向量请求不符合约定")
				}
				json.NewEncoder(w).Encode(map[string]any{"embeddings": tc.vectors})
			}))
			defer srv.Close()
			_, err := embed(t.Context(), srv.URL, []string{"商店资料"})
			if (err == nil) != tc.ok {
				t.Errorf("返回值校验错误 %v", err)
			}
		})
	}
}
