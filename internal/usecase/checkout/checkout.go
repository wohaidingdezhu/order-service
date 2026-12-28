// Package checkout 组织多商品结算流程，和单商品教学版共享库存。
package checkout

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"order-service/internal/entity"
)

type Repository interface {
	Create(context.Context, string, string, entity.Basket) (entity.Checkout, bool, error)
	Change(context.Context, string, int64, string) (entity.Checkout, error)
	List(context.Context, string, int64, string, int) (entity.CheckoutPage, error)
}

type Service struct{ Repository }

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var skuPattern = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)

func (s Service) Place(ctx context.Context, user, key string, b entity.Basket) (entity.Checkout, bool, error) {
	if user == "" || !keyPattern.MatchString(key) || len(b.Items) == 0 || len(b.Items) > 20 || (b.Coupon != "" && b.Coupon != "SAVE10") {
		return entity.Checkout{}, false, entity.ErrInvalid
	}
	// 统一按 SKU 排序，避免甲先锁 A 再锁 B、乙先锁 B 再锁 A。
	slices.SortFunc(b.Items, func(a, b entity.Line) int { return strings.Compare(a.SKU, b.SKU) })
	for i, item := range b.Items {
		if !skuPattern.MatchString(item.SKU) || item.Quantity < 1 || item.Quantity > 100 || (i > 0 && b.Items[i-1].SKU == item.SKU) {
			return entity.Checkout{}, false, entity.ErrInvalid
		}
	}
	return s.Create(ctx, user, key, b)
}

// Page 的筛选范围只影响订单列表。标签上的数量始终统计当前用户全部订单。
func (s Service) Page(ctx context.Context, user string, before int64, status string, limit int) (entity.CheckoutPage, error) {
	if user == "" || before < 0 || limit < 1 || limit > 50 {
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
	switch status {
	case "", "pending", "paid", "shipped", "completed", "expired", "cancelled", "returning", "refunded":
		return s.List(ctx, user, before, status, limit)
	default:
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
}
