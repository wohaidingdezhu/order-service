// Package checkout 组织多商品结算流程，和单商品教学版共享库存。
package checkout

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"order-service/internal/entity"
	"order-service/internal/usecase/agent"
)

type Repository interface {
	agent.Store
	PendingSummary(context.Context, string) (int64, int64, error)
	Create(context.Context, string, string, entity.Basket) (entity.Checkout, bool, error)
	PendingTasks(context.Context, string, entity.TaskQuery) (entity.TaskPage, error)
	Change(context.Context, entity.Actor, int64, string) (entity.Checkout, error)
	List(context.Context, string, int64, string, int) (entity.CheckoutPage, error)
}

type Service struct {
	Repository Repository
	Plan       agent.Planner
}

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var skuPattern = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)

func (s Service) Place(ctx context.Context, actor entity.Actor, key string, b entity.Basket) (entity.Checkout, bool, error) {
	if !actor.Allows("place") {
		return entity.Checkout{}, false, entity.ErrForbidden
	}
	if !keyPattern.MatchString(key) || len(b.Items) == 0 || len(b.Items) > 20 || (b.Coupon != "" && b.Coupon != "SAVE10") {
		return entity.Checkout{}, false, entity.ErrInvalid
	}
	// 统一按 SKU 排序，避免甲先锁 A 再锁 B、乙先锁 B 再锁 A。
	slices.SortFunc(b.Items, func(a, b entity.Line) int { return strings.Compare(a.SKU, b.SKU) })
	for i, item := range b.Items {
		if !skuPattern.MatchString(item.SKU) || item.Quantity < 1 || item.Quantity > 100 || (i > 0 && b.Items[i-1].SKU == item.SKU) {
			return entity.Checkout{}, false, entity.ErrInvalid
		}
	}
	return s.Repository.Create(ctx, actor.ID, key, b)
}

// Page 的筛选范围只影响订单列表。标签上的数量始终统计当前用户全部订单。
func (s Service) Page(ctx context.Context, actor entity.Actor, before int64, status string, limit int) (entity.CheckoutPage, error) {
	if !actor.Allows("list") {
		return entity.CheckoutPage{}, entity.ErrForbidden
	}
	if before < 0 || limit < 1 || limit > 50 {
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
	switch status {
	case "", "pending", "paid", "shipped", "completed", "expired", "cancelled", "returning", "refunded":
		return s.Repository.List(ctx, actor.ID, before, status, limit)
	default:
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
}

// Apply 在查库前检查角色，防止越权请求利用不同的状态码猜测订单是否存在。
func (s Service) Apply(ctx context.Context, actor entity.Actor, id int64, action string) (entity.Checkout, error) {
	if !actor.Allows(action) {
		return entity.Checkout{}, entity.ErrForbidden
	}
	return s.Repository.Change(ctx, actor, id, action)
}

func (s Service) Tasks(ctx context.Context, actor entity.Actor, q entity.TaskQuery) (entity.TaskPage, error) {
	status := actor.TaskStatus()
	if status == "" {
		return entity.TaskPage{}, entity.ErrForbidden
	}
	if q.Limit < 1 || q.Limit > 50 || q.After < 0 || q.ID < 0 || (q.After > 0 && q.ID > 0) {
		return entity.TaskPage{}, entity.ErrInvalid
	}
	return s.Repository.PendingTasks(ctx, status, q)
}
