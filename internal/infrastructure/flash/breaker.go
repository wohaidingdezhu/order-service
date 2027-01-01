package flash

import (
	"context"
	"errors"
	"sync"
	"time"

	"order-service/internal/entity"
)

// 仅保护新的预占请求。读取历史结果和已成交订单的补偿不能被新流量一起阻断。
const (
	failureLimit = 3
	cooldown     = 3 * time.Second
)

type breaker struct {
	mu       sync.Mutex
	failures int
	next     time.Time
	probing  bool
	epoch    uint64
	rejected uint64
}

// do 在锁外访问网络。旧请求即使较晚才成功，也不能覆盖新一轮的熔断状态。
func (b *breaker) do(ctx context.Context, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	if b.probing || time.Now().Before(b.next) {
		b.rejected++
		b.mu.Unlock()
		return entity.ErrFlashUnavailable
	}
	probe := !b.next.IsZero()
	b.probing = probe
	epoch := b.epoch
	b.mu.Unlock()

	err := fn()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.epoch != epoch {
		return err
	}
	b.probing = false
	// 客户端主动离开不能算成 Redis 故障。探测者离开时让下一个请求接替。
	if ctx.Err() != nil {
		return err
	}
	if !errors.Is(err, entity.ErrFlashUnavailable) {
		b.failures = 0
		b.next = time.Time{}
		return err
	}
	b.failures++
	if b.failures >= failureLimit {
		b.next = time.Now().Add(cooldown)
		b.epoch++
	}
	return err
}

// BreakerStats 返回当前是否限制新预占，以及本进程累计快速拒绝数。
func (s *Seats) BreakerStats() (bool, uint64) {
	b := &s.guard
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.next.IsZero(), b.rejected
}
