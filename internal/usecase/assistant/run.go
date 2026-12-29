// Package assistant 通过固定规则选择只读工具。它不接收任意函数名，也没有下单、支付和退款能力。
package assistant

import (
	"context"
	"fmt"
	"regexp"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

// Tools 仅注入两个查询函数。即使交易接口允许买家支付，助手仍然不能支付。
type Tools struct {
	Products func(context.Context) (repo.Catalog, error)
	Pending  func(context.Context, string) (int64, int64, error)
}

type Query struct {
	Intent string `json:"intent"`
	SKU    string `json:"sku"`
}

type Event struct {
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Source string `json:"source,omitempty"`
}

var sku = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)

// Validate 在打开事件流之前执行，参数错误、越权仍能用正常 HTTP 状态码表达。
func (q Query) Validate(actor entity.Actor) error {
	if !actor.Allows("list") {
		return entity.ErrForbidden
	}
	switch q.Intent {
	case "stock", "overview":
		if sku.MatchString(q.SKU) {
			return nil
		}
	case "pending", "pay":
		if q.SKU == "" {
			return nil
		}
	}
	return entity.ErrInvalid
}

// Run 将每次调用和返回值分别发出。写入失败或客户端取消后，不再启动下一步工具。
func (t Tools) Run(ctx context.Context, actor entity.Actor, q Query, write func(Event) error) error {
	if err := q.Validate(actor); err != nil {
		return err
	}
	emit := func(kind, text, source string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := write(Event{kind, text, source}); err != nil {
			return err
		}
		return ctx.Err()
	}
	if q.Intent == "pay" {
		return emit("denied", "助手没有支付权限。请前往我的订单核对金额并自行确认。", "")
	}
	if q.Intent == "stock" || q.Intent == "overview" {
		if err := emit("tool", "getStock("+q.SKU+")", ""); err != nil {
			return err
		}
		list, err := t.Products(ctx)
		if err != nil {
			return err
		}
		answer := "没有找到该商品。"
		for _, p := range list.Items {
			if p.SKU == q.SKU {
				answer = fmt.Sprintf("%s当前库存 %d 件。", p.Name, p.Stock)
				break
			}
		}
		if err := emit("result", answer, list.Source); err != nil {
			return err
		}
	}
	if q.Intent == "pending" || q.Intent == "overview" {
		if err := emit("tool", "pendingSummary(当前买家)", ""); err != nil {
			return err
		}
		count, cents, err := t.Pending(ctx, actor.ID)
		if err != nil {
			return err
		}
		answer := fmt.Sprintf("待支付 %d 笔，合计 ¥%d.%02d。", count, cents/100, cents%100)
		if err := emit("result", answer, "POSTGRES"); err != nil {
			return err
		}
	}
	return emit("done", "查询完成", "")
}
