// Package order 负责用例校验和分页，调用方无需了解 PostgreSQL 的类型。
package order

import (
	"context"
	"regexp"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

type Service struct {
	orders repo.Orders
}

func New(orders repo.Orders) *Service {
	return &Service{orders: orders}
}

var (
	skuPattern = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func (s *Service) Products(ctx context.Context) ([]entity.Product, error) {
	return s.orders.Products(ctx)
}

// Place 的第二个返回值区分首次创建与成功重试，供 HTTP 层选择 201 或 200。
func (s *Service) Place(ctx context.Context, owner, key string, in entity.Create) (entity.Order, bool, error) {
	if owner == "" || !keyPattern.MatchString(key) || !skuPattern.MatchString(in.SKU) ||
		in.Quantity < 1 || in.Quantity > 100 {
		return entity.Order{}, false, entity.ErrInvalid
	}
	return s.orders.Reserve(ctx, owner, key, in)
}

func (s *Service) Get(ctx context.Context, owner string, id int64) (entity.Order, error) {
	if owner == "" || id <= 0 {
		return entity.Order{}, entity.ErrInvalid
	}
	return s.orders.Get(ctx, owner, id)
}

type Page struct {
	Items      []entity.Order `json:"items"`
	NextBefore int64          `json:"next_before,omitempty"`
}

// List 多取一条来判断是否还有下一页，避免每次都 COUNT 全部订单。
func (s *Service) List(ctx context.Context, owner string, before int64, limit int) (Page, error) {
	if owner == "" || before < 0 || limit < 1 || limit > 50 {
		return Page{}, entity.ErrInvalid
	}
	items, err := s.orders.List(ctx, owner, before, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextBefore = items[limit-1].ID
	}
	return page, nil
}

// Change 将合法的目标状态交给仓储，在持有行锁时检查原状态，避免并发覆盖。
func (s *Service) Change(ctx context.Context, owner string, id int64, next entity.Status) (entity.Order, error) {
	if owner == "" || id <= 0 || (next != entity.Cancelled && next != entity.Confirmed) {
		return entity.Order{}, entity.ErrInvalid
	}
	return s.orders.Transition(ctx, owner, id, next)
}
