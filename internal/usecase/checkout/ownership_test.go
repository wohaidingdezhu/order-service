package checkout

import (
	"context"
	"slices"
	"sync"
	"testing"

	"order-service/internal/entity"
)

// 只替换本次测试会走到的 Create。仓储应该看到统一锁顺序，买家仍看到自己的输入顺序。
type sortedStore struct{ Repository }

func (sortedStore) Create(_ context.Context, _, _ string, b entity.Basket) (entity.Checkout, bool, error) {
	if !slices.Equal(b.Items, lines("BOOK", "MUG")) {
		return entity.Checkout{}, false, entity.ErrInvalid
	}
	return entity.Checkout{}, true, nil
}

func TestSharedBasket(t *testing.T) {
	s := &Service{Repository: sortedStore{}}
	b := entity.Basket{Items: lines("MUG", "BOOK")}
	buyer := entity.Actor{ID: "demo", Role: entity.Buyer}
	var wg sync.WaitGroup
	// 模拟同一份购物车被多个请求重试。用 -race 检查共享底层数组的读写。
	for range 8 {
		wg.Go(func() {
			if _, _, err := s.Place(t.Context(), buyer, "retry", b); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if !slices.Equal(b.Items, lines("MUG", "BOOK")) {
		t.Error("下单改变了调用方的商品顺序")
	}
}

// BenchmarkPlace 只测权限校验、复制排序、请求合并与准入。替身不访问数据库，
// ns/op 不能换算成带网络、行锁和事务提交的线上订单吞吐量。
func BenchmarkPlace(b *testing.B) {
	s := &Service{Repository: sortedStore{}}
	cart := entity.Basket{Items: lines("MUG", "BOOK")}
	buyer := entity.Actor{ID: "demo", Role: entity.Buyer}
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := s.Place(ctx, buyer, "bench", cart); err != nil {
			b.Fatal(err)
		}
	}
}
