// Package flash 组织活动预占、持久化、异步建单和补偿。HTTP 只返回已落库的申请。
package flash

import (
	"context"
	"errors"
	"time"

	"order-service/internal/entity"
)

type Store interface {
	FlashStatus(context.Context, string, string) (entity.FlashClaim, error)
	EnqueueFlash(context.Context, string, string) (entity.FlashClaim, error)
	LeaseFlash(context.Context) (string, error)
	FinishFlash(context.Context, string) (entity.FlashClaim, error)
	SettleFlash(context.Context, string) error
}

type Seats interface {
	Reserve(context.Context, string, string) error
	Settle(context.Context, entity.FlashClaim) error
}

type Service struct {
	Store Store
	Seats Seats
}

func Round(now time.Time) string { return now.UTC().Add(8 * time.Hour).Format("2006-01-02") }

func (s *Service) Status(ctx context.Context, actor entity.Actor) (entity.FlashClaim, error) {
	if !actor.Allows("place") {
		return entity.FlashClaim{}, entity.ErrForbidden
	}
	return s.Store.FlashStatus(ctx, Round(time.Now()), actor.ID)
}

func (s *Service) Join(ctx context.Context, actor entity.Actor, round string) (entity.FlashClaim, error) {
	if !actor.Allows("place") {
		return entity.FlashClaim{}, entity.ErrForbidden
	}
	if round != Round(time.Now()) {
		return entity.FlashClaim{}, entity.ErrFlashClosed
	}
	if err := s.Seats.Reserve(ctx, round, actor.ID); err != nil {
		return entity.FlashClaim{}, err
	}
	c, err := s.Store.EnqueueFlash(ctx, round, actor.ID)
	if errors.Is(err, entity.ErrFlashFull) {
		// Redis 丢失过状态，数据库确认没有空位。回收刚才的临时预占。
		_ = s.Seats.Settle(ctx, entity.FlashClaim{Owner: actor.ID, Round: round, Phase: "sold_out"})
	} else if err == nil && c.Phase != "queued" {
		// 重放终态时修复可能丢失的缓存。已有数据库结果始终优先。
		_ = s.Seats.Settle(ctx, c)
	}
	// 数据库异常可能意味着提交结果未知，交给重试或短租约处理，不能武断地释放名额。
	return c, err
}

// Consume 可能因消息重投而重复执行。先提交建单事务，再同步 Redis，最后标记结算。
// 每一步都可从上次结果继续，任一步失败都返回给投递层，不能提前确认消息。
func (s *Service) Consume(ctx context.Context, key string) error {
	c, err := s.Store.FinishFlash(ctx, key)
	if err != nil {
		return err
	}
	if err = s.Seats.Settle(ctx, c); err != nil {
		return err
	}
	return s.Store.SettleFlash(ctx, key)
}
