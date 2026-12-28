package entity

import "time"

// Line 只接收 SKU 和数量。定价来自服务端，客户端不能指定单价。
type Line struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

type Basket struct {
	Items  []Line `json:"items"`
	Coupon string `json:"coupon"`
}

type Snapshot struct {
	Line
	UnitPrice int64 `json:"unit_price_cents"`
}

type Checkout struct {
	ID      int64      `json:"id"`
	Items   []Snapshot `json:"items"`
	Coupon  string     `json:"coupon"`
	Total   int64      `json:"total_cents"`
	Status  string     `json:"status"`
	Created time.Time  `json:"created_at"`
	Expires time.Time  `json:"expires_at"`
}

// Next 用当前状态决定能否执行动作。支付回调可能在发货以后重试，不能倒退状态。
func (o Checkout) Next(action string, due bool) (string, error) {
	if o.Status == "pending" && due {
		return "expired", nil
	}
	if action == "pay" && (o.Status == "shipped" || o.Status == "completed" || o.Status == "returning" || o.Status == "refunded") {
		return o.Status, nil
	}
	rules := map[string][2]string{
		"pay": {"pending", "paid"}, "cancel": {"pending", "cancelled"},
		"ship": {"paid", "shipped"}, "receive": {"shipped", "completed"},
		"return": {"completed", "returning"}, "refund": {"returning", "refunded"},
	}
	pair, ok := rules[action]
	if ok && (o.Status == pair[0] || o.Status == pair[1]) {
		return pair[1], nil
	}
	return "", ErrTransition
}
