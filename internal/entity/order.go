// Package entity 定义订单的业务语言。这一层可以脱离 HTTP 和数据库单独测试。
package entity

import (
	"errors"
	"time"
)

var (
	ErrInvalid      = errors.New("invalid input")
	ErrProduct      = errors.New("product not found")
	ErrOrder        = errors.New("order not found")
	ErrCheckoutBusy = errors.New("checkout queue full")
	ErrStock        = errors.New("insufficient stock")
	ErrKey          = errors.New("idempotency key reused with different input")
	ErrTransition   = errors.New("invalid order transition")
)

type Status string

const (
	Pending   Status = "pending"
	Confirmed Status = "confirmed"
	Cancelled Status = "cancelled"
)

// Product 是可售库存的快照。客户端看到 10 件，并不保证下一秒还能买到 10 件。
type Product struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Stock      int    `json:"stock"`
}

// Create 只包含用户能决定的字段。用户身份从凭证解析，价格从数据库取。
type Create struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

type Order struct {
	ID             int64     `json:"id"`
	SKU            string    `json:"sku"`
	Quantity       int       `json:"quantity"`
	UnitPriceCents int64     `json:"unit_price_cents"`
	TotalCents     int64     `json:"total_cents"`
	Status         Status    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
}

// Transition 改编自 go-clean-template 的 Task.Transition。
// 返回值 changed 决定是否执行数据库写入。重复取消必须成功，但不能多退库存。
func (o *Order) Transition(next Status) (changed bool, err error) {
	if next != Confirmed && next != Cancelled {
		return false, ErrTransition
	}
	if o.Status == next {
		return false, nil
	}
	if o.Status != Pending {
		return false, ErrTransition
	}
	o.Status = next
	return true, nil
}
