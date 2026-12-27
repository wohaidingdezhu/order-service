package order

import (
	"errors"
	"strings"
	"testing"

	"order-service/internal/entity"
)

func TestRejectInvalidBeforeSQL(t *testing.T) {
	s := New(nil) // 这些输入都应在接触数据库之前失败。
	for _, tc := range []struct {
		owner, key, sku string
		quantity        int
	}{
		{"", "k", "GO-BOOK", 1}, {"alice", "", "GO-BOOK", 1}, {"alice", strings.Repeat("k", 65), "GO-BOOK", 1},
		{"alice", "k", "go book", 1}, {"alice", "k", "GO-BOOK", 0}, {"alice", "k", "GO-BOOK", 101},
	} {
		_, _, err := s.Place(t.Context(), tc.owner, tc.key, entity.Create{SKU: tc.sku, Quantity: tc.quantity})
		if !errors.Is(err, entity.ErrInvalid) {
			t.Errorf("%+v err=%v", tc, err)
		}
	}
	for _, limit := range []int{-1, 0, 51} {
		if _, err := s.List(t.Context(), "alice", 0, limit); !errors.Is(err, entity.ErrInvalid) {
			t.Errorf("limit=%d err=%v", limit, err)
		}
	}
}
