// Package repo 描述业务需要的持久化能力。一个写方法就是一次完整事务。
package repo

import (
	"context"

	"order-service/internal/entity"
)

type Orders interface {
	Products(ctx context.Context) ([]entity.Product, error)
	Reserve(ctx context.Context, owner, key string, input entity.Create) (order entity.Order, created bool, err error)
	Get(ctx context.Context, owner string, id int64) (entity.Order, error)
	List(ctx context.Context, owner string, before int64, limit int) ([]entity.Order, error)
	Transition(ctx context.Context, owner string, id int64, next entity.Status) (entity.Order, error)
}
