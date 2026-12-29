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

// Delivery 展示事件写入、发送确认和业务消费三个独立时刻。
// 消费者可能在发送端写回 sent_at 之前完成入账。
type Delivery struct {
	Actor    Role       `json:"actor_role,omitempty"`
	ID       int64      `json:"event_id"`
	Status   string     `json:"status"`
	Created  time.Time  `json:"created_at"`
	Sent     *time.Time `json:"sent_at"`
	Received *time.Time `json:"received_at"`
	Attempts int        `json:"attempts"`
	Points   int64      `json:"points"`
}

type CheckoutRow struct {
	Checkout
	Events []Delivery `json:"events"`
}

type CheckoutPage struct {
	Items  []CheckoutRow  `json:"items"`
	Next   int64          `json:"next_before"`
	Counts map[string]int `json:"counts"`
}

// Task 只提供工作台需要的商品和金额，不暴露用户标识、优惠券、订单历史或幂等键。
type Task struct {
	ID     int64      `json:"id"`
	Items  []Snapshot `json:"items"`
	Total  int64      `json:"total_cents"`
	Status string     `json:"status"`
}

// TaskQuery 的 After 是上一页最后展示的订单号。按单号查询与翻页互斥。
type TaskQuery struct {
	After int64
	ID    int64
	Limit int
}

type TaskPage struct {
	Items []Task `json:"items"`
	Next  int64  `json:"next_after"`
}
