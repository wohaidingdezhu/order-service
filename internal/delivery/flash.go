package delivery

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"
	amqp "github.com/rabbitmq/amqp091-go"
	"order-service/internal/entity"
	"order-service/internal/usecase/flash"
)

const FlashQueue = "shiwu.flash.mug.v1"

// FlashPipeline 独立于积分和通知队列。代理确认只说明收到消息，终态补偿完成后才停止重投。
func FlashPipeline(s *flash.Service, name string) Pipeline {
	return Pipeline{
		Name: name,
		Relay: func(ctx context.Context, publish Publish) (bool, error) {
			id, err := s.Store.LeaseFlash(ctx)
			if err != nil || id == "" {
				return false, err
			}
			return true, publish(ctx, id)
		},
		Handle: func(ctx context.Context, msg amqp.Delivery) error {
			key := string(msg.Body)
			var id pgtype.UUID
			if len(key) != 36 || id.Scan(key) != nil || key != msg.MessageId {
				return msg.Reject(false)
			}
			if err := s.Consume(ctx, key); err != nil {
				if errors.Is(err, entity.ErrFlashUnknown) {
					return msg.Reject(false)
				}
				return err
			}
			return msg.Ack(false)
		},
	}
}
