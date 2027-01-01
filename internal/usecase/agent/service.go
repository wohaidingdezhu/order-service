// Package agent 每次只推进一个持久化检查点。模型只选工具，订单号与操作者来自服务端。
package agent

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"order-service/internal/entity"
	"order-service/internal/usecase/assistant"
	"order-service/internal/usecase/inflight"
)

type Store interface {
	StartRun(context.Context, string, int64) (entity.Run, error)
	Runs(context.Context, string) ([]entity.Run, error)
	LoadRun(context.Context, string, int64) (entity.Run, error)
	CommitRun(context.Context, entity.Actor, int64, string, int, entity.Observation) (entity.Run, error)
}

type Planner func(ctx context.Context, status string, completed, allowed []string) (string, error)
type commandKey struct {
	owner   string
	run     int64
	version int
	command string
}

type Service struct {
	steps     sync.Map
	decisions inflight.Group[commandKey, entity.Run]
	planning  atomic.Bool
	Store     Store
	Plan      Planner
}

func (s *Service) Advance(ctx context.Context, actor entity.Actor, id int64, cmd string, version int) (entity.Run, error) {
	if !actor.Allows("list") {
		return entity.Run{}, entity.ErrForbidden
	}
	key := commandKey{actor.ID, id, version, cmd}
	if cmd != "step" {
		// 只有完全相同的决定可以共用提交结果。批准和拒绝必须分别竞争数据库中的同一行。
		r, _, err := s.decisions.Do(ctx, key, func() (entity.Run, error) { return s.advance(ctx, actor, id, cmd, version) })
		return r, err
	}
	// 同一个检查点只让一个请求进入规划。不同用户不能通过这个键探测彼此的任务。
	if _, busy := s.steps.LoadOrStore(key, struct{}{}); busy {
		return entity.Run{}, entity.ErrCheckpoint
	}
	defer s.steps.Delete(key)
	return s.advance(ctx, actor, id, cmd, version)
}

func (s *Service) advance(ctx context.Context, actor entity.Actor, id int64, cmd string, version int) (entity.Run, error) {
	r, err := s.Store.LoadRun(ctx, actor.ID, id)
	if err != nil {
		return entity.Run{}, err
	}
	if err = r.ValidateCommand(cmd, version); err != nil {
		return entity.Run{}, err
	}
	// ValidateCommand 通过且版本不同，只可能是完全一致的终态重放，无需再取写锁。
	if version != len(r.Steps) {
		return r, nil
	}
	var step entity.Observation
	if cmd == "step" {
		allowed := r.Available()
		step.Tool = allowed[0]
		step.Source = "规则"
		// 不持有订单锁等待模型。工具执行时，仓储会重新检查版本和状态。
		if s.Plan != nil && len(allowed) > 1 {
			step = s.choose(ctx, r, allowed)
			if err := ctx.Err(); err != nil {
				return entity.Run{}, err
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

// 只在调用规划器期间占用本进程的推理名额，等待数据库时及时让给其他任务。
func (s *Service) choose(ctx context.Context, r entity.Run, allowed []string) entity.Observation {
	fallback := entity.Observation{Tool: allowed[0], Source: "规则回退"}
	// CompareAndSwap 把“检查空闲”和“占用名额”合成一个原子操作。分开 Load 和 Store
	// 会让两个请求都看到空闲。这个标志只管本实例，跨实例的步骤版本仍由数据库校验。
	if !s.planning.CompareAndSwap(false, true) {
		fallback.Source = "模型忙 · 规则回退"
		return fallback
	}
	defer s.planning.Store(false)
	var done []string
	for _, v := range r.Steps {
		done = append(done, v.Tool)
	}
	status := "未查询"
	if r.Has("inspect_order") {
		status = r.Order.Status
	}
	// 给规划器独立副本。即使它改动切片，也不会改变稍后用于校验返回值的白名单。
	choice, err := s.Plan(ctx, status, done, slices.Clone(allowed))
	if err != nil || !slices.Contains(allowed, choice) {
		return fallback
	}
	return entity.Observation{Tool: choice, Source: "本机 Qwen"}
}
