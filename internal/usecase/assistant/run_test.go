package assistant

import (
	"context"
	"errors"
	"testing"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

func TestCancelStopsBeforeSecondTool(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tools := Tools{
		Products: func(context.Context) (repo.Catalog, error) { return repo.Catalog{}, nil },
		Pending: func(context.Context, string) (int64, int64, error) {
			t.Fatal("取消后还在访问订单")
			return 0, 0, nil
		},
	}
	n := 0
	err := tools.Run(ctx, entity.Actor{ID: "alice", Role: entity.Buyer}, Query{Intent: "overview", SKU: "GO-MUG"}, func(e Event) error {
		n++
		if e.Kind == "result" {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || n != 2 {
		t.Fatalf("取消后应只收到两个事件，实际 %d %v", n, err)
	}
}

func TestReadOnly(t *testing.T) {
	a := entity.Actor{ID: "alice", Role: entity.Buyer}
	for _, q := range []Query{{Intent: "stock", SKU: ""}, {Intent: "stock", SKU: "x !"}, {Intent: "overview", SKU: ""}, {Intent: "refund", SKU: ""}, {Intent: "pending", SKU: "GO-MUG"}} {
		if !errors.Is(q.Validate(a), entity.ErrInvalid) {
			t.Fatal(q)
		}
	}
	var events []Event
	err := (Tools{}).Run(t.Context(), a, Query{Intent: "pay", SKU: ""}, func(e Event) error { events = append(events, e); return nil })
	if err != nil || len(events) != 1 || events[0].Kind != "denied" {
		t.Fatalf("应只返回拒绝事件 %+v", events)
	}
}
