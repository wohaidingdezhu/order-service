// Package assistant 通过固定规则选择只读工具。它不接收任意函数名，也没有下单、支付和退款能力。
package assistant

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

// Tools 只注入查询函数和可选的资料检索、重排函数，助手无法修改订单。
type Tools struct {
	Rank     Rank
	Search   Search
	Products func(context.Context) (repo.Catalog, error)
	Pending  func(context.Context, string) (int64, int64, error)
}

type Query struct {
	Question string `json:"question,omitempty"`
	Topic    string `json:"topic,omitempty"`
	Intent   string `json:"intent"`
	SKU      string `json:"sku"`
}

type Event struct {
	Trace  string `json:"trace,omitempty"`
	Topic  string `json:"topic,omitempty"`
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
	if q.Intent == "guide" {
		if q.SKU != "" {
			return entity.ErrInvalid
		}
		if q.Topic != "" {
			if findTopic(q.Topic) != nil && q.Question == "" {
				return nil
			}
			return entity.ErrInvalid
		}
		if strings.TrimSpace(q.Question) == "" || utf8.RuneCountInString(q.Question) > 120 {
			return entity.ErrInvalid
		}
		return nil
	}
	if q.Question != "" || q.Topic != "" {
		return entity.ErrInvalid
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
	send := func(e Event) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := write(e); err != nil {
			return err
		}
		return ctx.Err()
	}
	emit := func(kind, text, source string) error { return send(Event{Kind: kind, Text: text, Source: source}) }
	if q.Intent == "guide" {
		if err := t.guide(ctx, q, send); err != nil {
			return err
		}
		return emit("done", "查询完成", "")
	}
	if q.Intent == "pay" {
		return emit("denied", "助手没有支付权限，也不能代为下单、取消、发货、收货或退款。请在对应业务页面核对并自行确认。", "")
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
