// Package delivery 负责把订单事件投递给 RabbitMQ，并将已消费的事件记入站内通知和积分流水。
package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Publish 仅在消息已路由且收到代理确认后返回 nil。
type Publish func(context.Context, string) error

// RelayOne 用一条 UPDATE 短暂领取事件。等待网络时不占用数据库事务。
// 同一订单按事件号发送，较早的事件在重试期间不会阻塞其他订单。
func RelayOne(ctx context.Context, db *pgxpool.Pool, publish Publish) (bool, error) {
	const claim = `
 WITH candidate AS (
   SELECT o.event_id FROM order_outbox o
   WHERE o.sent_at IS NULL AND o.retry_at<=now()
     AND NOT EXISTS (SELECT 1 FROM order_outbox prev WHERE prev.checkout_id=o.checkout_id
                     AND prev.sent_at IS NULL AND prev.event_id<o.event_id)
   ORDER BY o.retry_at,o.event_id LIMIT 1 FOR UPDATE OF o SKIP LOCKED
 )
 UPDATE order_outbox o SET attempts=o.attempts+1,retry_at=now()+interval '15 seconds'
 FROM candidate c WHERE o.event_id=c.event_id
 RETURNING o.event_id, o.message_id::text, o.attempts`
	var key string
	var id int64
	var attempt int
	err := db.QueryRow(ctx, claim).Scan(&id, &key, &attempt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("领取事件: %w", err)
	}
	if err = publish(ctx, key); err != nil {
		return true, fmt.Errorf("投递事件 %d: %w", id, err)
	}
	// 确认后写回时校验领取次数，超时的旧实例不能覆盖其他实例的处理结果。
	tag, err := db.Exec(ctx, `UPDATE order_outbox SET sent_at=clock_timestamp()
    WHERE event_id=$1 AND attempts=$2 AND sent_at IS NULL`, id, attempt)
	if err != nil {
		return true, fmt.Errorf("写回发送状态: %w", err)
	}
	if tag.RowsAffected() == 1 {
		slog.Info("消息已确认", "event_id", id, "attempt", attempt)
	}
	return true, nil
}

var ErrUnknown = errors.New("消息不属于当前订单库")

// Receive 把事件编号当作唯一凭证。金额和状态只从本地订单库读取。
// 同一条 INSERT 既保存通知，又登记积分。重投时主键冲突，积分不会重复累加。
func Receive(ctx context.Context, db *pgxpool.Pool, key string) error {
	const consume = `
 WITH source AS (
   SELECT o.event_id, o.status, c.total_cents
   FROM order_outbox o JOIN checkouts c ON c.id=o.checkout_id
   WHERE o.message_id=$1::uuid
 ), receipt AS (
   INSERT INTO order_receipts(event_id,points)
   SELECT event_id, CASE status
     WHEN 'completed' THEN total_cents/100
     WHEN 'refunded' THEN -(total_cents/100)
     ELSE 0 END
   FROM source ON CONFLICT(event_id) DO NOTHING RETURNING event_id
 )
 SELECT source.event_id,receipt.event_id IS NOT NULL FROM source LEFT JOIN receipt USING(event_id)`
	var id int64
	var inserted bool
	err := db.QueryRow(ctx, consume, key).Scan(&id, &inserted)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknown
	}
	if err != nil {
		return fmt.Errorf("保存通知: %w", err)
	}
	slog.Info("处理通知", "event_id", id, "new_receipt", inserted)
	return nil
}
