package checkout

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"order-service/internal/entity"
)

const flashCols = "id::text,round,owner_id,phase,coalesce(checkout_id,0),attempts"

func scanClaim(row pgx.Row) (entity.FlashClaim, error) {
	var c entity.FlashClaim
	err := row.Scan(&c.ID, &c.Round, &c.Owner, &c.Phase, &c.OrderID, &c.Attempts)
	return c, err
}

func (s Store) FlashStatus(ctx context.Context, round, owner string) (entity.FlashClaim, error) {
	c, err := scanClaim(s.DB.QueryRow(ctx, "SELECT "+flashCols+" FROM flash_claims WHERE round=$1 AND owner_id=$2", round, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return entity.FlashClaim{Round: round, Phase: "ready"}, nil
	}
	return c, err
}

// Redis 重启或预占租约超时时，数据库仍严格限制名额。只串行化同一场次的短事务。
func (s Store) EnqueueFlash(ctx context.Context, round, owner string) (entity.FlashClaim, error) {
	var c entity.FlashClaim
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,1))", round); err != nil {
			return err
		}
		var err error
		c, err = scanClaim(tx.QueryRow(ctx, "SELECT "+flashCols+" FROM flash_claims WHERE round=$1 AND owner_id=$2", round, owner))
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		c, err = scanClaim(tx.QueryRow(ctx, `INSERT INTO flash_claims(round,owner_id)
          SELECT $1,$2 WHERE (SELECT count(*) FROM flash_claims WHERE round=$1 AND phase IN ('queued','ordered'))<$3
          RETURNING `+flashCols, round, owner, entity.FlashQuota))
		if errors.Is(err, pgx.ErrNoRows) {
			return entity.ErrFlashFull
		}
		return err
	})
	return c, err
}

// 领取后即提交，不持有数据库锁等待 RabbitMQ。确认丢失或进程崩溃后可再次发送同一编号。
func (s Store) LeaseFlash(ctx context.Context) (string, error) {
	var key string
	err := s.DB.QueryRow(ctx, `WITH next AS (
        SELECT id FROM flash_claims WHERE settled_at IS NULL AND retry_at<=now()
        ORDER BY retry_at,id LIMIT 1 FOR UPDATE SKIP LOCKED
    ) UPDATE flash_claims f SET attempts=attempts+1,retry_at=now()+interval '30 seconds'
      FROM next WHERE f.id=next.id RETURNING f.id::text`).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return key, err
}

// 任务终态与建单在一个事务中提交。重复投递只能读到原结果，不能再次扣减库存。
func (s Store) FinishFlash(ctx context.Context, key string) (entity.FlashClaim, error) {
	var c entity.FlashClaim
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		c, err = scanClaim(tx.QueryRow(ctx, "SELECT "+flashCols+" FROM flash_claims WHERE id=$1 FOR UPDATE", key))
		if errors.Is(err, pgx.ErrNoRows) {
			return entity.ErrFlashUnknown
		}
		if err != nil || c.Phase != "queued" {
			return err
		}
		var stale bool
		if err = tx.QueryRow(ctx, "SELECT created_at < clock_timestamp()-interval '2 minutes' FROM flash_claims WHERE id=$1", key).Scan(&stale); err != nil {
			return err
		}
		c.Phase = "expired"
		if !stale {
			var price int64
			var stock int
			if err = tx.QueryRow(ctx, "SELECT price_cents,stock FROM products WHERE sku='GO-MUG' FOR UPDATE").Scan(&price, &stock); err != nil {
				return err
			}
			c.Phase = "sold_out"
			if stock > 0 {
				items := []entity.Snapshot{{Line: entity.Line{SKU: "GO-MUG", Quantity: 1}, UnitPrice: price}}
				// 冒号不在普通下单的外部幂等键字符集中，用户不能预先占用这个键。
				order, err := insertCheckout(ctx, tx, c.Owner, "flash:"+c.ID, items, "", price)
				if err != nil {
					return err
				}
				c.OrderID = order.ID
				c.Phase = "ordered"
			}
		}
		_, err = tx.Exec(ctx, "UPDATE flash_claims SET phase=$2,checkout_id=NULLIF($3::bigint,0) WHERE id=$1", key, c.Phase, c.OrderID)
		return err
	})
	if err == nil && c.Phase == "ordered" && s.Invalidate != nil {
		s.Invalidate(ctx)
	}
	return c, err
}

func (s Store) SettleFlash(ctx context.Context, key string) error {
	// 用数据库时钟计算从申请到落账的耗时，覆盖消息等待、建单和 Redis 结算。
	// 两次投递并发到达时，只有真正把 NULL 改成时间的那次 UPDATE 会返回行。
	var phase string
	var seconds float64
	err := s.DB.QueryRow(ctx, `UPDATE flash_claims SET settled_at=clock_timestamp()
        WHERE id=$1 AND phase<>'queued' AND settled_at IS NULL
        RETURNING phase, greatest(0,extract(epoch FROM settled_at-created_at))::float8`, key).Scan(&phase, &seconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil && s.OnSettled != nil {
		s.OnSettled(phase, seconds)
	}
	return err
}
