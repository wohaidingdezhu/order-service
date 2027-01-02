package integration_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/entity"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

func TestAgentStatus(t *testing.T) {
	l := setup(t)
	get := func(user string, code int) string {
		t.Helper()
		return string(expect(t, l.auth("GET", "agent/status", l.access[user]), code))
	}
	if get("a", 200) != `{"database":true,"model":"disabled"}` {
		t.Fatal("默认服务不应启用模型")
	}
	var probes atomic.Int32
	online := true
	db := true
	shop := &checkout.Service{Repository: shopdb.Store{DB: l.db},
		Plan: func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
			t.Fatal("检查状态触发了推理")
			return entity.ToolChoice{}, nil
		},
		ModelReady: func(ctx context.Context) bool {
			probes.Add(1)
			if _, ok := ctx.Deadline(); !ok {
				t.Error("模型检查没有截止时间")
			}
			return online
		}}
	ready := func(context.Context) error {
		if !db {
			return errors.New("private database detail")
		}
		return nil
	}
	l.router = v1.New(order.New(persistent.New(l.db)), ready, accounts, shop, nil, nil)
	l.login(t)
	get("", 401)
	get("s", 403)
	get("m", 403)
	if probes.Load() != 0 {
		t.Fatal("越权检查触达了模型")
	}
	if get("a", 200) != `{"database":true,"model":"available"}` {
		t.Fatal("模型未识别")
	}
	online = false
	if get("a", 200) != `{"database":true,"model":"unavailable"}` {
		t.Fatal("模型掉线后仍显示在线")
	}
	db = false
	online = true
	if get("b", 200) != `{"database":false,"model":"available"}` {
		t.Fatal("未分开返回数据库和模型状态")
	}
	if probes.Load() != 3 {
		t.Fatal(probes.Load())
	}
}
