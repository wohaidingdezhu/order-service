package checkout

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"

	"order-service/internal/entity"
)

func lines(skus ...string) []entity.Line {
	items := make([]entity.Line, len(skus))
	for i, sku := range skus {
		items[i] = entity.Line{SKU: sku, Quantity: 1}
	}
	return items
}

func occupy(t *testing.T, a *admission, items []entity.Line, count int) {
	t.Helper()
	for range count {
		if err := a.enter(t.Context(), items); err != nil {
			t.Fatal(err)
		}
	}
}

func checkEmpty(t *testing.T, a *admission) {
	t.Helper()
	if a.active != 0 || len(a.bySKU) != 0 || a.queue.Len() != 0 {
		t.Fatalf("名额未归还 active=%d sku=%v queued=%d", a.active, a.bySKU, a.queue.Len())
	}
}

func TestAllOrNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a admission
		mug, book, both := lines("MUG"), lines("BOOK"), lines("BOOK", "MUG")
		occupy(t, &a, mug, maxPerSKU)
		done := make(chan error, 1)
		go func() { done <- a.enter(t.Context(), both) }()
		synctest.Wait()
		if a.queue.Len() != 1 || a.bySKU["BOOK"] != 0 {
			t.Fatal("排队中的混合订单占用了书的名额")
		}
		occupy(t, &a, book, maxPerSKU)
		a.leave(mug)
		if a.queue.Len() != 1 {
			t.Fatal("书的名额不足，不可放行")
		}
		a.leave(book)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		a.leave(both)
		for range maxPerSKU - 1 {
			a.leave(book)
			a.leave(mug)
		}
		checkEmpty(t, &a)
	})
}

func TestQueueFullAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a admission
		mug, book := lines("MUG"), lines("BOOK")
		occupy(t, &a, mug, maxPerSKU)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		for range maxQueued {
			go func() {
				if err := a.enter(ctx, mug); !errors.Is(err, context.Canceled) {
					t.Errorf("等待者取消失败 %v", err)
				}
			}()
		}
		synctest.Wait()
		if a.queue.Len() != maxQueued || !errors.Is(a.enter(t.Context(), mug), entity.ErrCheckoutBusy) {
			t.Fatal("队列已满仍然接收等待者")
		}
		// 排队名额用完，能立即执行的冷门商品仍可进入。
		occupy(t, &a, book, 1)
		a.leave(book)
		cancel()
		synctest.Wait()
		for range maxPerSKU {
			a.leave(mug)
		}
		checkEmpty(t, &a)
	})
}

func TestGlobalCapacityAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a admission
		for i := range maxActive {
			occupy(t, &a, lines(fmt.Sprint(i)), 1)
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			cart := lines("ANOTHER")
			if err := a.enter(ctx, cart); err == nil {
				a.leave(cart)
			} else if !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
		synctest.Wait()
		if a.queue.Len() != 1 {
			t.Fatal("总并发上限失效")
		}
		// 允许等待者在被选中后才看到取消信号。无论谁先完成，都只能归还一次。
		a.leave(lines("0"))
		cancel()
		synctest.Wait()
		for i := 1; i < maxActive; i++ {
			a.leave(lines(fmt.Sprint(i)))
		}
		if !errors.Is(a.enter(ctx, lines("CANCELLED")), context.Canceled) {
			t.Fatal("已取消请求不应占用名额")
		}
		checkEmpty(t, &a)
	})
}

// 同时归还两种满额商品时，两个只买单品的人都应被唤醒。只看全局减一会漏掉其中一个。
func TestMixedReleaseWakesTwo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a admission
		both := lines("BOOK", "MUG")
		occupy(t, &a, both, maxPerSKU)
		book, mug := lines("BOOK"), lines("MUG")
		done := make(chan error, 2)
		go func() { done <- a.enter(t.Context(), book) }()
		go func() { done <- a.enter(t.Context(), mug) }()
		synctest.Wait()
		a.leave(both)
		synctest.Wait()
		if len(done) != 2 || a.queue.Len() != 0 {
			t.Fatal("两张单品票应同时获准")
		}
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		a.leave(book)
		a.leave(mug)
		for range maxPerSKU - 1 {
			a.leave(both)
		}
		checkEmpty(t, &a)
	})
}
