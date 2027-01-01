package checkout

import (
	"math/rand/v2"
	"testing"

	"order-service/internal/entity"
)

// 同一批输入同时交给优化队列和朴素的完整扫描。后者每次从现有订单重算计数，
// 不复用 reserve 或 releaseLocked，避免两种实现带着同一个错误通过测试。
func TestAdmissionAgainstFullScan(t *testing.T) {
	r := rand.New(rand.NewPCG(12, 512))
	var a admission
	var active, waiting []*ticket
	canEnter := func(t *ticket) bool {
		if len(active) >= maxActive {
			return false
		}
		for _, line := range t.items {
			n := 0
			for _, prev := range active {
				for _, l := range prev.items {
					if l.SKU == line.SKU {
						n++
					}
				}
			}
			if n >= maxPerSKU {
				return false
			}
		}
		return true
	}
	for step := 0; step < 4000 || len(active) > 0; step++ {
		switch {
		case step < 4000 && (len(active) == 0 || len(waiting) < 30 && r.IntN(10) < 6):
			// 二进制掩码生成所有非空组合，包含冷门商品、热销商品与混合订单。
			items := []entity.Line{}
			for mask, i := 1+r.IntN(15), 0; mask != 0; mask, i = mask>>1, i+1 {
				if mask&1 == 1 {
					items = append(items, entity.Line{SKU: string(rune('A' + i)), Quantity: 1})
				}
			}
			x := &ticket{items: items, ready: make(chan struct{})}
			ok := canEnter(x)
			if a.reserve(items) != ok {
				t.Fatalf("第 %d 步入队判断不一致", step)
			}
			if ok {
				active = append(active, x)
			} else {
				a.queue.PushBack(x)
				waiting = append(waiting, x)
			}
		case len(waiting) > 0 && r.IntN(5) == 0:
			a.queue.Remove(a.queue.Front())
			waiting = waiting[1:]
		default:
			i := r.IntN(len(active))
			a.leave(active[i].items)
			active = append(active[:i], active[i+1:]...)
			remaining := waiting[:0]
			for _, x := range waiting {
				want := canEnter(x)
				select {
				case <-x.ready:
					if !want {
						t.Fatalf("第 %d 步错误唤醒", step)
					}
					active = append(active, x)
				default:
					if want {
						t.Fatalf("第 %d 步漏掉可放行的票", step)
					}
					remaining = append(remaining, x)
				}
			}
			waiting = remaining
		}
		if a.active != len(active) || a.queue.Len() != len(waiting) {
			t.Fatal("队列计数不一致", step)
		}
	}
	checkEmpty(t, &a)
}
