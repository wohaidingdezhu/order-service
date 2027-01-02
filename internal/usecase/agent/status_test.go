package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"order-service/internal/entity"
)

// 让探测停在模型请求处。16 个页面同时刷新时应共享一次检查，关掉其中一个页面不影响其他等待者。
func TestSharedStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var db, model, done atomic.Int32
		release := make(chan struct{})
		s := Service{
			Ready: func(context.Context) error { db.Add(1); return nil },
			Plan: func(context.Context, string, []string, []string) (entity.ToolChoice, error) {
				panic("检查不应触发推理")
			},
			ModelReady: func(ctx context.Context) bool {
				model.Add(1)
				select {
				case <-release:
					return true
				case <-ctx.Done():
					return false
				}
			},
		}
		inspect := func() {
			got, err := s.Inspect(t.Context())
			if err != nil || !got.Database || got.Model != "available" {
				t.Error(got, err)
			}
			done.Add(1)
		}
		go inspect()
		synctest.Wait()
		for range 14 {
			go inspect()
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			if _, err := s.Inspect(ctx); !errors.Is(err, context.Canceled) {
				t.Error("等待者退出失败", err)
			}
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		close(release)
		synctest.Wait()
		if db.Load() != 1 || model.Load() != 1 || done.Load() != 15 {
			t.Fatal(db.Load(), model.Load(), done.Load())
		}
		inspect()
		if model.Load() != 2 {
			t.Fatal("旧结果不应缓存")
		}
	})
}

func TestSlowProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := Service{
			Ready:      func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
			Plan:       func(context.Context, string, []string, []string) (entity.ToolChoice, error) { panic("不应推理") },
			ModelReady: func(context.Context) bool { return true },
		}
		start := time.Now()
		result, err := s.Inspect(t.Context())
		if time.Since(start) != time.Second || err != nil || result.Database || result.Model != "available" {
			t.Fatal(result, err)
		}
	})
}
