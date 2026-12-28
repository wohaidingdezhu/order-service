// Package order 通过 pgx 访问 PostgreSQL。下面的 $1 等占位符只绑定数据，
// SQL 的表名、列名和排序方向由程序固定。
package order

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

type store struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) repo.Orders { return &store{db: db} }

const columns = "id, sku, quantity, unit_price_cents, total_cents, status, created_at"

func scan(row pgx.Row) (entity.Order, error) {
	var o entity.Order
	err := row.Scan(&o.ID, &o.SKU, &o.Quantity, &o.UnitPriceCents, &o.TotalCents, &o.Status, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, entity.ErrOrder
	}
	return o, err
}

func (s *store) Products(ctx context.Context) (repo.Catalog, error) {
	rows, err := s.db.Query(ctx, "SELECT sku, name, price_cents, stock FROM products ORDER BY sku")
	if err != nil {
		return repo.Catalog{}, fmt.Errorf("products: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entity.Product])
	return repo.Catalog{Items: items, Source: "POSTGRES"}, err
}

func (s *store) Get(ctx context.Context, owner string, id int64) (entity.Order, error) {
	// 在 SQL 里限定所有者，别人的订单与不存在的订单对外都返回 404。
	return scan(s.db.QueryRow(ctx, "SELECT "+columns+" FROM orders WHERE owner_id=$1 AND id=$2", owner, id))
}

func (s *store) List(ctx context.Context, owner string, before int64, limit int) ([]entity.Order, error) {
	rows, err := s.db.Query(ctx, "SELECT "+columns+` FROM orders
        WHERE owner_id=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC LIMIT $3`, owner, before, limit)
	if err != nil {
		return nil, fmt.Errorf("orders list: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[entity.Order])
}

// Reserve 把占用幂等键和扣库存放在同一个事务中。回调返回错误时 pgx 自动回滚。
func (s *store) Reserve(ctx context.Context, owner, key string, in entity.Create) (entity.Order, bool, error) {
	var result entity.Order
	var created bool
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// 1. 先占键。并发重试会等前一个写入提交或回滚。商品单价也在此时快照。
		o, err := scan(tx.QueryRow(ctx, `INSERT INTO orders(owner_id,request_key,sku,quantity,unit_price_cents)
            SELECT $1,$2,sku,$3,price_cents FROM products WHERE sku=$4
            ON CONFLICT (owner_id,request_key) DO NOTHING RETURNING `+columns,
			owner, key, in.Quantity, in.SKU))
		if errors.Is(err, entity.ErrOrder) {
			// 2. 没有新行可能是重试，也可能是商品不存在。读已提交隔离级别下，
			// 下一条 SELECT 能看到刚才等待的事务提交的订单。
			result, err = replay(ctx, tx, owner, key, in)
			return err
		}
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}

		// 3. 不在 Go 里先读再减。并发写同一商品时，等待者会重新判断 stock 条件。
		tag, err := tx.Exec(ctx, `UPDATE products SET stock=stock-$1
            WHERE sku=$2 AND stock >= $1`, in.Quantity, in.SKU)
		if err != nil {
			return fmt.Errorf("reserve stock: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return entity.ErrStock
		}
		result, created = o, true
		return nil
	})
	if err != nil {
		return entity.Order{}, false, fmt.Errorf("reserve: %w", err)
	}
	return result, created, nil
}

func replay(ctx context.Context, tx pgx.Tx, owner, key string, in entity.Create) (entity.Order, error) {
	o, err := scan(tx.QueryRow(ctx, "SELECT "+columns+" FROM orders WHERE owner_id=$1 AND request_key=$2", owner, key))
	if errors.Is(err, entity.ErrOrder) {
		return entity.Order{}, entity.ErrProduct
	}
	if err != nil {
		return entity.Order{}, err
	}
	if o.SKU != in.SKU || o.Quantity != in.Quantity {
		return entity.Order{}, entity.ErrKey
	}
	// 返回同一订单的当前状态。即使已取消，重试原请求也不会重新扣库存。
	return o, nil
}

func (s *store) Transition(ctx context.Context, owner string, id int64, next entity.Status) (entity.Order, error) {
	var result entity.Order
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// FOR UPDATE 锁住这一张订单。确认和取消同时到达时，后到者读到的是新状态。
		o, err := scan(tx.QueryRow(ctx, "SELECT "+columns+" FROM orders WHERE owner_id=$1 AND id=$2 FOR UPDATE", owner, id))
		if err != nil {
			return err
		}
		changed, err := o.Transition(next)
		if err != nil {
			return err
		}
		result = o
		if !changed {
			return nil
		}
		if _, err = tx.Exec(ctx, "UPDATE orders SET status=$1 WHERE owner_id=$2 AND id=$3", next, owner, id); err != nil {
			return fmt.Errorf("update status: %w", err)
		}
		if next == entity.Cancelled {
			// 状态变更和库存回补必须一起成功。确认时已经扣过库存，不能扣第二次。
			_, err = tx.Exec(ctx, "UPDATE products SET stock=stock+$1 WHERE sku=$2", o.Quantity, o.SKU)
		}
		return err
	})
	if err != nil {
		return entity.Order{}, fmt.Errorf("transition: %w", err)
	}
	return result, nil
}
