// 命令 demo 是一个真正的 HTTP 客户端，可以和服务端日志对照阅读。
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "演示中断，请先在另一个终端执行 make dev。", err)
		os.Exit(1)
	}
}

func run() error {
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	key := rand.Text()
	request := func(method, path, body string, want int) (int64, error) {
		req, err := http.NewRequest(method, "http://"+os.Getenv("HTTP_ADDR")+"/v1"+path, bytes.NewBufferString(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("ALICE_TOKEN"))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", key)
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 16384))
		if err != nil {
			return 0, err
		}
		fmt.Printf("%s %s → %d\n%s\n\n", method, path, res.StatusCode, data)
		if res.StatusCode != want {
			return 0, fmt.Errorf("预期 HTTP %d，收到 %d", want, res.StatusCode)
		}
		if path != "/orders" {
			return 0, nil
		}
		var o struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(data, &o); err != nil {
			return 0, err
		}
		return o.ID, nil
	}
	if _, err := request("GET", "/products", "", 200); err != nil {
		return err
	}
	const body = `{"sku":"GO-BOOK","quantity":2}`
	fmt.Println("买两本书，再用同一个幂等键重试。请比较两次返回的 id。")
	id, err := request("POST", "/orders", body, 201)
	if err != nil {
		return err
	}
	again, err := request("POST", "/orders", body, 200)
	if err != nil {
		return err
	}
	if id <= 0 || again != id {
		return fmt.Errorf("两次订单号不一致 %d / %d", id, again)
	}
	if _, err := request("GET", "/products", "", 200); err != nil {
		return err
	}
	fmt.Println("取消订单，检查库存是否恢复。")
	if _, err := request("POST", fmt.Sprintf("/orders/%d/cancel", id), "", 200); err != nil {
		return err
	}
	_, err = request("GET", "/products", "", 200)
	return err
}
