// Package agent 每次只推进一个持久化检查点。模型只选工具，订单号与操作者来自服务端。
package agent

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"order-service/internal/entity"
	"order-service/internal/telemetry"
	"order-service/internal/usecase/assistant"
	"order-service/internal/usecase/inflight"
)

type Store interface {
	StartRun(context.Context, string, int64) (entity.Run, error)
	Runs(context.Context, string) ([]entity.Run, error)
	LoadRun(context.Context, string, int64) (entity.Run, error)
	CommitRun(context.Context, entity.Actor, int64, string, int, entity.Observation) (entity.Run, error)
}

type Planner func(ctx context.Context, status string, completed, allowed []string) (entity.ToolChoice, error)

// PlanSample 描述一次规划尝试。即使之后事务冲突、请求取消，已经消耗的计算资源也应计入监控。
type PlanSample struct {
	Result  string
	Elapsed time.Duration
	Usage   *entity.TokenUsage
}

type commandKey struct {
	owner   string
	run     int64
	version int
	command string
}

type Service struct {
	Ready      func(context.Context) error
	ModelReady func(context.Context) bool
	probes     inflight.Group[struct{}, Status]
	steps      sync.Map
	decisions  inflight.Group[commandKey, entity.Run]
	planning   atomic.Bool
	Store      Store
	Plan       Planner
	OnPlan     func(PlanSample)
}

func (s *Service) Advance(ctx context.Context, actor entity.Actor, id int64, cmd string, version int) (entity.Run, error) {
	if !actor.Allows("list") {
		return entity.Run{}, entity.ErrForbidden
	}
	key := commandKey{actor.ID, id, version, cmd}
	if cmd != "step" {
		// 只有完全相同的决定可以共用提交结果。批准和拒绝必须分别竞争数据库中的同一行。
		r, _, err := s.decisions.Do(ctx, key, func() (entity.Run, error) { return s.advance(ctx, actor, id, cmd, version) })
		// 只有数据库确认已终止才能中断模型。失败、越权或版本过期的 stop 不得影响运行中的任务。
		if err == nil && cmd == "stop" && r.Phase == "stopped" {
			key.command = "step"
			if cancel, ok := s.steps.Load(key); ok {
				cancel.(context.CancelCauseFunc)(entity.ErrCheckpoint)
			}
		}
		return r, err
	}
	// 同一个检查点只让一个请求进入规划。不同用户不能通过这个键探测彼此的任务。
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if _, busy := s.steps.LoadOrStore(key, cancel); busy {
		return entity.Run{}, entity.ErrCheckpoint
	}
	defer s.steps.Delete(key)
	r, err := s.advance(work, actor, id, cmd, version)
	// 模型的 HTTP 请求会收到取消信号。旧步骤向调用者报告版本冲突，避免把正常终止误记为 500。
	if context.Cause(work) == entity.ErrCheckpoint {
		trace.SpanFromContext(ctx).AddEvent("agent.interrupted")
		return entity.Run{}, entity.ErrCheckpoint
	}
	return r, err
}

func (s *Service) advance(ctx context.Context, actor entity.Actor, id int64, cmd string, version int) (entity.Run, error) {
	loadCtx, loadSpan := telemetry.Start(ctx, "agent.load")
	r, err := s.Store.LoadRun(loadCtx, actor.ID, id)
	loadSpan.End()
	if err != nil {
		return entity.Run{}, err
	}
	if err = r.ValidateCommand(cmd, version); err != nil {
		return entity.Run{}, err
	}
	// ValidateCommand 通过且版本不同，只可能是完全一致的终态重放，无需再取写锁。
	if version != len(r.Steps) {
		trace.SpanFromContext(ctx).AddEvent("agent.replay")
		return r, nil
	}
	var step entity.Observation
	if cmd == "step" {
		planCtx, planSpan := telemetry.Start(ctx, "agent.plan")
		allowed := r.Available()
		step.Tool = allowed[0]
		step.Source = "规则"
		// 不持有订单锁等待模型。工具执行时，仓储会重新检查版本和状态。
		if s.Plan != nil && len(allowed) > 1 {
			step = s.choose(planCtx, r, allowed)
		}
		// 来源是服务端定义的“规则、回退或本机模型”，绝不记录提示词和模型原始输出。
		planSpan.SetAttributes(attribute.String("agent.source", step.Source))
		planSpan.End()
		if err := ctx.Err(); err != nil {
			return entity.Run{}, err
		}
		step.Result, err = executeTool(ctx, r, step.Tool)
		if err != nil {
			return entity.Run{}, err
		}
	}
	// 到这里命令已经通过 ValidateCommand，只能是 step、approve、reject、stop。
	commitCtx, commitSpan := telemetry.Start(ctx, "agent.commit."+cmd)
	defer commitSpan.End()
	return s.Store.CommitRun(commitCtx, actor, id, cmd, version, step)
}

func executeTool(ctx context.Context, r entity.Run, tool string) (string, error) {
	_, span := telemetry.Start(ctx, "agent.tool."+tool)
	defer span.End()
	// 只读工具基于已保存的订单快照执行。提交前仍需重新锁定并比对当前订单。
	o := r.Order
	switch tool {
	case "inspect_order":
		label := map[string]string{"pending": "待支付", "completed": "已完成"}[o.Status]
		return fmt.Sprintf("订单 #%d · %s · ¥%d.%02d", o.ID, label, o.Total/100, o.Total%100), nil
	case "count_items":
		count := 0
		for _, x := range o.Items {
			count += x.Quantity
		}
		return fmt.Sprintf("整单共 %d 种商品，合计 %d 件。", len(o.Items), count), nil
	case "read_cancel_rule", "read_return_rule":
		return assistant.ActionRule(r.Action()), nil
	default:
		return "", entity.ErrInvalid
	}
}

// 只在调用规划器期间占用本进程的推理名额，等待数据库时及时让给其他任务。
func (s *Service) choose(ctx context.Context, r entity.Run, allowed []string) entity.Observation {
	fallback := entity.Observation{Tool: allowed[0], Source: "规则回退"}
	// CompareAndSwap 把“检查空闲”和“占用名额”合成一个原子操作。分开 Load 和 Store
	// 会让两个请求都看到空闲。这个标志只管本实例，跨实例的步骤版本仍由数据库校验。
	if !s.planning.CompareAndSwap(false, true) {
		fallback.Source = "模型忙 · 规则回退"
		s.observe(ctx, PlanSample{Result: "busy"})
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
	start := time.Now()
	choice, err := s.Plan(ctx, status, done, slices.Clone(allowed))
	sample := PlanSample{Elapsed: time.Since(start), Usage: choice.Usage, Result: "ok"}
	step := fallback
	switch {
	case ctx.Err() != nil:
		sample.Result = "canceled"
	case err != nil || !slices.Contains(allowed, choice.Tool):
		sample.Result = "fallback"
	default:
		step.Tool, step.Source = choice.Tool, "本机 Qwen"
	}
	// 时钟由 Go 控制，计时包括 HTTP 往返和输出校验，不包含后续 SQL、工具执行和人工等待。
	step.Inference = &entity.Inference{DurationMS: sample.Elapsed.Milliseconds(), Usage: sample.Usage}
	s.observe(ctx, sample)
	return step
}

func (s *Service) observe(ctx context.Context, sample PlanSample) {
	span := trace.SpanFromContext(ctx)
	span.SetAttributes(attribute.String("agent.plan_result", sample.Result))
	if u := sample.Usage; u != nil {
		span.SetAttributes(attribute.Int("agent.input_tokens", u.Input), attribute.Int("agent.output_tokens", u.Output))
	}
	if s.OnPlan != nil {
		s.OnPlan(sample)
	}
}
