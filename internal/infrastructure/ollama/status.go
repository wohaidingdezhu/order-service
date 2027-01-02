package ollama

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

const localBase = "http://127.0.0.1:11459"
const labBase = "http://labmodel:11434"
const chatModel = "qwen2.5:0.5b"

func Ready(ctx context.Context) bool    { return hasModel(ctx, localBase) }
func LabReady(ctx context.Context) bool { return hasModel(ctx, labBase) }

// 只查配置的推理服务是否列出目标模型，不发聊天请求，避免健康检查占用推理名额。
// 模型清单、磁盘信息、服务地址及错误原文不传给前端。
func hasModel(ctx context.Context, base string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/tags", nil)
	if err != nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var catalog struct{ Models []struct{ Name string } }
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&catalog) != nil {
		return false
	}
	for _, m := range catalog.Models {
		if m.Name == chatModel {
			return true
		}
	}
	return false
}
