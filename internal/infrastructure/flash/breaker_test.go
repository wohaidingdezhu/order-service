package flash

import (
	"context"
	"order-service/internal/entity"
	"testing"
	"testing/synctest"
	"time"
)

func TestBreakerRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Seats{}
		run := func(err error) { s.guard.do(t.Context(), func() error { return err }) }
		fail := func() { run(entity.ErrFlashUnavailable) }
		// 同一批中的迟到成功不能解开已经打开的熔断器。
		release := make(chan struct{})
		go s.guard.do(t.Context(), func() error { <-release; return nil })
		synctest.Wait()
		fail()
		fail()
		run(entity.ErrFlashRate)
		fail()
		fail()
		if open, _ := s.BreakerStats(); open {
			t.Fatal("限频应打断连续失败")
		}
		fail()
		close(release)
		synctest.Wait()
		if open, _ := s.BreakerStats(); !open {
			t.Fatal("迟到成功覆盖新状态")
		}
		reject := func() {
			if err := s.guard.do(t.Context(), func() error { t.Error("熔断期间仍访问 Redis"); return nil }); err != entity.ErrFlashUnavailable {
				t.Error(err)
			}
		}
		reject()
		time.Sleep(cooldown)
		fail()
		reject()
		time.Sleep(cooldown)
		resume := make(chan struct{})
		go s.guard.do(t.Context(), func() error { <-resume; return entity.ErrFlashFull })
		synctest.Wait()
		for range 128 {
			go reject()
		}
		synctest.Wait()
		close(resume)
		synctest.Wait()
		if open, n := s.BreakerStats(); open || n != 130 {
			t.Fatal(open, n)
		}
		run(nil)
	})
}

func TestCallerCancellation(t *testing.T) {
	var b breaker
	for range 5 {
		ctx, cancel := context.WithCancel(t.Context())
		b.do(ctx, func() error { cancel(); return entity.ErrFlashUnavailable })
		cancel()
	}
	if b.failures != 0 {
		t.Fatal("主动取消不应熔断")
	}
}
