package checkout

import (
	"container/list"
	"context"
	"sync"

	"order-service/internal/entity"
)

// 应用的 PostgreSQL 池有 12 条连接。限制 v2 建单事务，给支付、查询等操作留出空间。
// 这些是单实例内的并发上限，不能替代跨实例库存检查，也不限制每秒请求数。
const (
	maxActive = 8
	maxPerSKU = 3
	maxQueued = 512
)

type admission struct {
	mu     sync.Mutex
	active int
	bySKU  map[string]int
	queue  list.List
}

type ticket struct {
	items []entity.Line
	ready chan struct{}
}

// reserve 在同一把锁下检查整个购物车。拿不到杯子的名额时也不占书的名额。
// 调用前 Place 已验证商品编号且去除重复 SKU 的可能。
func (a *admission) reserve(items []entity.Line) bool {
	if a.active >= maxActive {
		return false
	}
	// nil map 可以读，缺失的键返回 int 零值。先只读检查所有 SKU，全部满足后再写。
	for _, item := range items {
		if a.bySKU[item.SKU] >= maxPerSKU {
			return false
		}
	}
	if a.bySKU == nil {
		a.bySKU = make(map[string]int)
	}
	a.active++
	for _, item := range items {
		a.bySKU[item.SKU]++
	}
	return true
}

// enter 只让已拿齐名额的请求进入 Repository。等待期间不占数据库连接，也不持有互斥锁。
func (a *admission) enter(ctx context.Context, items []entity.Line) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	if a.reserve(items) {
		a.mu.Unlock()
		return nil
	}
	if a.queue.Len() >= maxQueued {
		a.mu.Unlock()
		return entity.ErrCheckoutBusy
	}
	t := ticket{items: items, ready: make(chan struct{})}
	elem := a.queue.PushBack(&t)
	a.mu.Unlock()
	// 两个通道同时就绪时 select 不保证优先处理取消，所以离开 select 后还要检查 ctx.Err()。
	// 挂起前已释放锁，否则归还名额的人拿不到锁，也就永远无法 close(t.ready)。
	select {
	case <-t.ready:
	case <-ctx.Done():
	}
	if err := ctx.Err(); err != nil {
		a.mu.Lock()
		// 取消与唤醒可能同时发生。被唤醒时名额已预留，必须归还；否则只需摘除排队记录。
		select {
		case <-t.ready:
			a.releaseLocked(items)
		default:
			a.queue.Remove(elem)
		}
		a.mu.Unlock()
		return err
	}
	return nil
}

func (a *admission) leave(items []entity.Line) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.releaseLocked(items)
}

func (a *admission) releaseLocked(items []entity.Line) {
	a.active--
	for _, item := range items {
		a.bySKU[item.SKU]--
		if a.bySKU[item.SKU] == 0 {
			delete(a.bySKU, item.SKU)
		}
	}
	// 按到达顺序找能立即执行的请求，跳过仍被热销商品挡住的购物车。
	// 一次归还多个 SKU 可能使多笔订单就绪，只唤醒已获得名额的请求。
	for e := a.queue.Front(); e != nil && a.active < maxActive; {
		// Remove 会断开当前节点与链表的联系，必须提前保存下一项。
		next := e.Next()
		t := e.Value.(*ticket)
		if a.reserve(t.items) {
			a.queue.Remove(e)
			close(t.ready)
		}
		e = next
	}
}

// AdmissionStats 只在读取瞬时计数时加锁，不在锁中执行采集或网络操作。
func (s *Service) AdmissionStats() (active, waiting int) {
	s.gate.mu.Lock()
	defer s.gate.mu.Unlock()
	return s.gate.active, s.gate.queue.Len()
}
