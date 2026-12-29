package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const EmbedModel = "qwen3-embedding:0.6b"

// Embed 拒绝静默截断。文档和问题必须使用同一模型和相同维度。
func Embed(ctx context.Context, lines []string) ([][]float32, error) {
	return embed(ctx, "http://127.0.0.1:11459/api/embed", lines)
}

func embed(ctx context.Context, endpoint string, lines []string) ([][]float32, error) {
	if len(lines) == 0 {
		return nil, errors.New("没有待编码的段落")
	}
	body, err := json.Marshal(map[string]any{"model": EmbedModel, "input": lines, "truncate": false})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct{ Embeddings [][]float32 }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&out) != nil || len(out.Embeddings) != len(lines) {
		return nil, errors.New("模型没有返回完整向量")
	}
	for _, v := range out.Embeddings {
		if len(v) != 1024 {
			return nil, errors.New("向量维度不匹配")
		}
		var norm float64
		for _, x := range v {
			norm += float64(x) * float64(x)
		}
		if norm < 0.99 || norm > 1.01 {
			return nil, errors.New("模型返回的向量未归一化")
		}
	}
	return out.Embeddings, nil
}
