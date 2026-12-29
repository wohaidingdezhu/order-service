// Package agent 每次只推进一个持久化检查点。模型只选工具，订单号与操作者来自服务端。
package agent

import (
	"context"
	"fmt"
	"slices"

	"order-service/internal/entity"
	"order-service/internal/usecase/assistant"
)

type Store interface {
	StartRun(context.Context, string, int64) (entity.Run, error)
	Runs(context.Context, string) ([]entity.Run, error)
	LoadRun(context.Context, string, int64) (entity.Run, error)
	CommitRun(context.Context, entity.Actor, int64, string, int, entity.Observation) (entity.Run, error)
}

type Planner func(ctx context.Context, status string, completed, allowed []string) (string, error)
type Service struct {
	Store Store
	Plan  Planner
}

func (s Service) Advance(ctx context.Context, actor entity.Actor, id int64, cmd string, version int) (entity.Run, error) {
	if !actor.Allows("list") {
		return entity.Run{}, entity.ErrForbidden
	}
	r, err := s.Store.LoadRun(ctx, actor.ID, id)
	if err != nil {
		return entity.Run{}, err
	}
	if err = r.ValidateCommand(cmd, version); err != nil {
		return entity.Run{}, err
	}
	var step entity.Observation
	if cmd == "step" {
		allowed := r.Available()
		step.Tool = allowed[0]
		step.Source = "规则"
		// 不持有订单锁等待模型。工具执行时，仓储会重新检查版本和状态。
		if s.Plan != nil && len(allowed) > 1 {
			var done []string
			for _, v := range r.Steps {
				done = append(done, v.Tool)
			}
			status := "未查询"
			if r.Has("inspect_order") {
				status = r.Order.Status
			}
			choice, err := s.Plan(ctx, status, done, slices.Clone(allowed))
			if ctx.Err() != nil {
				return entity.Run{}, ctx.Err()
			}
			if err != nil || !slices.Contains(allowed, choice) {
				step.Source = "规则回退"
			} else {
				step.Tool = choice
				step.Source = "本机 Qwen"
			}
		}
		// 只读工具基于已保存的订单快照执行。提交前仍需重新锁定并比对当前订单。
		o := r.Order
		switch step.Tool {
		case "inspect_order":
			label := map[string]string{"pending": "待支付", "completed": "已完成"}[o.Status]
			step.Result = fmt.Sprintf("订单 #%d · %s · ¥%d.%02d", o.ID, label, o.Total/100, o.Total%100)
		case "count_items":
			count := 0
			for _, x := range o.Items {
				count += x.Quantity
			}
			step.Result = fmt.Sprintf("整单共 %d 种商品，合计 %d 件。", len(o.Items), count)
		case "read_cancel_rule", "read_return_rule":
			step.Result = assistant.ActionRule(r.Action())
		default:
			return entity.Run{}, entity.ErrInvalid
		}
	}
	return s.Store.CommitRun(ctx, actor, id, cmd, version, step)
}
