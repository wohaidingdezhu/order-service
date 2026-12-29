package entity

import "errors"

var ErrForbidden = errors.New("role cannot perform action")

type Role string

const (
	Buyer     Role = "buyer"
	Merchant  Role = "merchant"
	Support   Role = "support"
	Scheduler Role = "scheduler"
)

// Actor 只能由可信凭证或内部定时任务创建。角色决定操作范围，买家 ID 决定订单归属。
type Actor struct {
	ID   string
	Role Role
}

func (a Actor) Allows(action string) bool {
	if a.ID == "" {
		return false
	}
	switch a.Role {
	case Buyer:
		return action == "place" || action == "list" || action == "cancel" || action == "pay" || action == "receive" || action == "return"
	case Merchant:
		return action == "ship"
	case Support:
		return action == "refund"
	case Scheduler:
		return action == "expire"
	}
	return false
}

// TaskStatus 由服务端决定待办范围。空值不代表所有订单。
func (a Actor) TaskStatus() string {
	switch {
	case a.Allows("ship"):
		return "paid"
	case a.Allows("refund"):
		return "returning"
	}
	return ""
}
