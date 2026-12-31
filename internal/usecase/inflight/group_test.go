package inflight

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// 用 Wait 等待 goroutine 全部阻塞，避免靠 Sleep 猜测请求顺序。
func TestSharedCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g Group[string, int]
		release := make(chan struct{})
		go func() {
			n, leader, err := g.Do(t.Context(), "a", func() (int, error) { <-release; return 7, nil })
			if err != nil || !leader || n != 7 {
				t.Error("执行者结果异常")
			}
		}()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			_, leader, err := g.Do(ctx, "a", func() (int, error) { return 1, nil })
			if !errors.Is(err, context.Canceled) || leader {
				t.Error("等待者无法独立取消")
			}
		}()
		go func() {
			n, leader, err := g.Do(t.Context(), "a", func() (int, error) { return 8, nil })
			if err != nil || leader || n != 7 {
				t.Error("未复用执行结果")
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		if n, ok, _ := g.Do(t.Context(), "b", func() (int, error) { return 3, nil }); !ok || n != 3 {
			t.Fatal("不同键不应互相阻塞")
		}
		close(release)
		synctest.Wait()
		if len(g.running) != 0 {
			t.Fatal("任务结束后仍持有请求")
		}
	})
}

func TestCancelledLeader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g Group[string, int]
		ctx, cancel := context.WithCancel(t.Context())
		go g.Do(ctx, "a", func() (int, error) { <-ctx.Done(); return 0, ctx.Err() })
		synctest.Wait()
		go func() {
			n, leader, err := g.Do(t.Context(), "a", func() (int, error) { return 8, nil })
			if err != nil || !leader || n != 8 {
				t.Error("等待者未接替被取消的执行者")
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
	})
}

// 上层会捕获执行者的 panic。等待者需要收到明确的失败，后续请求也不能永远卡住。
func TestPanicReleasesWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var g Group[string, int]
		release := make(chan struct{})
		go func() {
			defer func() {
				if recover() != "interrupted" {
					t.Error("执行者的 panic 应向上层传播")
				}
			}()
			g.Do(t.Context(), "a", func() (int, error) {
				<-release
				panic("interrupted")
			})
		}()
		synctest.Wait()
		go func() {
			_, leader, err := g.Do(t.Context(), "a", func() (int, error) { return 8, nil })
			if leader || !errors.Is(err, errInterrupted) {
				t.Error("等待者未收到执行中断错误")
			}
		}()
		synctest.Wait()
		close(release)
		synctest.Wait()
		if n, leader, err := g.Do(t.Context(), "a", func() (int, error) { return 9, nil }); !leader || err != nil || n != 9 {
			t.Fatal("异常中断后无法再次执行")
		}
	})
}
