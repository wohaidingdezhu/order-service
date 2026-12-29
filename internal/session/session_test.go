package session

import (
	"order-service/internal/entity"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	m := New()
	now := time.Unix(1700000000, 0)
	m.now = func() time.Time { return now }
	a := entity.Actor{ID: "alice", Role: entity.Buyer}
	first, err := m.Start(a)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := m.Verify(first.Access); err != nil || got != a {
		t.Fatal("初始身份错误")
	}
	for _, raw := range []string{"", first.Refresh, first.Access + "x"} {
		if _, _, err := m.Verify(raw); err == nil {
			t.Fatal("接受了错误凭证")
		}
	}
	now = now.Add(accessLifetime)
	if _, _, err := m.Verify(first.Access); err == nil {
		t.Fatal("过期应拒绝")
	}
	next, err := m.Refresh(first.Refresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Refresh(first.Refresh); err == nil {
		t.Fatal("旧刷新令牌不能重用")
	}
	_, id, err := m.Verify(next.Access)
	if err != nil {
		t.Fatal(err)
	}
	m.Revoke(id)
	if _, _, err = m.Verify(next.Access); err == nil {
		t.Fatal("注销后访问未失效")
	}
	if _, err = m.Refresh(next.Refresh); err == nil {
		t.Fatal("注销后仍能刷新")
	}
	p, _ := m.Start(a)
	now = now.Add(sessionLifetime)
	if _, err = m.Refresh(p.Refresh); err == nil {
		t.Fatal("会话到期后仍能刷新")
	}
}

func TestConcurrentRefresh(t *testing.T) {
	m := New()
	first, err := m.Start(entity.Actor{ID: "merchant", Role: entity.Merchant})
	if err != nil {
		t.Fatal(err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if _, err := m.Refresh(first.Refresh); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("并发刷新成功 %d 次", wins.Load())
	}
	if _, _, err := m.Verify(first.Access); err == nil {
		t.Fatal("刷新后旧访问令牌仍然有效")
	}
}
