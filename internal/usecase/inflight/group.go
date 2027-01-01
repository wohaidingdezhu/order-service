// Package inflight 只合并同一进程中正在执行的相同请求，完成后不缓存结果。
// 跨进程的幂等性仍由数据库的唯一约束、行锁和事务保证。
package inflight

import (
	"context"
	"errors"
	"sync"
)

var errInterrupted = errors.New("共享操作意外中断")

type call[V any] struct {
	done  chan struct{}
	value V
	err   error
}

// comparable 约束保证 K 可以当 map 键。V 可以是订单等不可比较的值，调用方只读共享结果。
type Group[K comparable, V any] struct {
	mu      sync.Mutex
	running map[K]*call[V]
}

// Do 的第二个返回值表示当前调用是否亲自执行了 fn。等待者可单独退出。
// 若执行者被取消，仍有时间预算的等待者重新竞争执行权，使用自己的 context。
func (g *Group[K, V]) Do(ctx context.Context, key K, fn func() (V, error)) (V, bool, error) {
	var zero V
	for {
		if err := ctx.Err(); err != nil {
			return zero, false, err
		}
		g.mu.Lock()
		if c := g.running[key]; c != nil {
			// 互斥锁保护的是在途表。等待网络或数据库时释放锁，让其他键能继续工作。
			g.mu.Unlock()
			select {
			case <-ctx.Done():
				return zero, false, ctx.Err()
			case <-c.done:
				// 读到关闭信号就能看到执行者在 close 之前写入的结果。
				// errors.Is 会沿包装链查找原因，适用于 fmt.Errorf 用 %w 附加上下文的错误。
				if errors.Is(c.err, context.Canceled) || errors.Is(c.err, context.DeadlineExceeded) {
					continue
				}
				return c.value, false, c.err
			}
		}
		if g.running == nil {
			g.running = make(map[K]*call[V])
		}
		c := &call[V]{done: make(chan struct{}), err: errInterrupted}
		g.running[key] = c
		g.mu.Unlock()
		// 即使业务代码 panic，也要移除键并唤醒等待者。写值发生在关闭通道前。
		defer func() {
			g.mu.Lock()
			delete(g.running, key)
			close(c.done)
			g.mu.Unlock()
		}()
		c.value, c.err = fn()
		return c.value, true, c.err
	}
}
