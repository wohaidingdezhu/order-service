package checkout

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"order-service/internal/entity"
)

type delayedStore struct {
	Repository
	release chan struct{}
}

func (s delayedStore) Create(context.Context, string, string, entity.Basket) (entity.Checkout, bool, error) {
	<-s.release
	return entity.Checkout{ID: 7}, true, nil
}

// synctest 用虚拟时间控制两段等待，避免依赖真实 CPU 忙闲和 goroutine 调度顺序。
func TestAttemptTiming(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		events := make(chan Attempt, 3)
		store := delayedStore{release: make(chan struct{})}
		s := Service{Repository: store, OnAttempt: func(a Attempt) { events <- a }}
		items := lines("MUG")
		occupy(t, &s.gate, items, maxPerSKU)
		submit := func(ctx context.Context, key string) error {
			_, _, err := s.Place(ctx, entity.Actor{ID: "a", Role: entity.Buyer}, key, entity.Basket{Items: items})
			return err
		}
		for range 2 {
			go func() {
				if err := submit(t.Context(), "same"); err != nil {
					t.Error(err)
				}
			}()
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := submit(ctx, "other"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		synctest.Wait()
		canceled := <-events
		if canceled.Admitted || canceled.Repository != 0 || canceled.Admission != time.Second {
			t.Fatalf("取消计时异常 %+v", canceled)
		}
		s.gate.leave(items)
		synctest.Wait()
		time.Sleep(2 * time.Second)
		close(store.release)
		synctest.Wait()
		if len(events) != 1 {
			t.Fatal("重试合并后只能有一个执行样本", len(events))
		}
		done := <-events
		if !done.Admitted || done.Err != nil || done.Admission != time.Second || done.Repository != 2*time.Second {
			t.Fatalf("阶段划分错误 %+v", done)
		}
		for range maxPerSKU - 1 {
			s.gate.leave(items)
		}
		checkEmpty(t, &s.gate)
	})
}
