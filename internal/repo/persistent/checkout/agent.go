package checkout

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"order-service/internal/entity"
)

const runColumns = "id,snapshot,phase,steps,updated_at"

func scanRun(row pgx.Row) (entity.Run, error) {
	var r entity.Run
	err := row.Scan(&r.ID, &r.Order, &r.Phase, &r.Steps, &r.Updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, entity.ErrRun
	}
	return r, err
}

func (s Store) LoadRun(ctx context.Context, user string, id int64) (entity.Run, error) {
	return scanRun(s.DB.QueryRow(ctx, "SELECT "+runColumns+" FROM agent_runs WHERE owner_id=$1 AND id=$2", user, id))
}

// 未结束任务始终可恢复，历史记录只展示最近十条。
func (s Store) Runs(ctx context.Context, user string) ([]entity.Run, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+runColumns+` FROM agent_runs WHERE owner_id=$1 AND phase IN ('running','review')
 UNION ALL (SELECT `+runColumns+` FROM agent_runs WHERE owner_id=$1 AND phase NOT IN ('running','review') ORDER BY updated_at DESC,id DESC LIMIT 10)
 ORDER BY updated_at DESC,id DESC`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[entity.Run])
}

func lockOwned(ctx context.Context, tx pgx.Tx, user string, id int64) (entity.Checkout, bool, error) {
	o, err := scan(tx.QueryRow(ctx, "SELECT "+cols+" FROM checkouts WHERE owner_id=$1 AND id=$2 FOR UPDATE", user, id))
	if err != nil {
		return o, false, err
	}
	var due bool
	err = tx.QueryRow(ctx, "SELECT clock_timestamp()>=$1::timestamptz", o.Expires).Scan(&due)
	return o, due, err
}

func (s Store) StartRun(ctx context.Context, user string, orderID int64) (entity.Run, error) {
	var r entity.Run
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		o, due, err := lockOwned(ctx, tx, user, orderID)
		if err != nil {
			return err
		}
		if o.Status != "completed" && (o.Status != "pending" || due) {
			return entity.ErrTransition
		}
		// 订单行锁串行化同一笔订单的创建请求。已有任务直接返回，不清空检查点。
		r, err = scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM agent_runs WHERE owner_id=$1 AND checkout_id=$2 AND phase IN ('running','review')", user, orderID))
		if !errors.Is(err, entity.ErrRun) {
			return err
		}
		r, err = scanRun(tx.QueryRow(ctx, "INSERT INTO agent_runs(owner_id,checkout_id,snapshot) VALUES($1,$2,$3) RETURNING "+runColumns, user, orderID, o))
		return err
	})
	return r, err
}

// CommitRun 始终先锁任务再锁订单。工具结果、审批、库存流水、Outbox 和任务终态共用一次提交。
func (s Store) CommitRun(ctx context.Context, actor entity.Actor, id int64, cmd string, version int, step entity.Observation) (entity.Run, error) {
	var r entity.Run
	var invalidate bool
	if !actor.Allows("list") {
		return r, entity.ErrForbidden
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		r, err = scanRun(tx.QueryRow(ctx, "SELECT "+runColumns+" FROM agent_runs WHERE owner_id=$1 AND id=$2 FOR UPDATE", actor.ID, id))
		if err != nil {
			return err
		}
		if err = r.ValidateCommand(cmd, version); err != nil {
			return err
		}
		// 与已保存决定完全相同的重试，直接返回原结果。
		if version != len(r.Steps) {
			return nil
		}
		switch cmd {
		case "stop", "reject":
			r.Phase = map[string]string{"stop": "stopped", "reject": "rejected"}[cmd]
			step = entity.Observation{Tool: cmd, Source: "买家", Result: "任务已结束，未修改订单。"}
		default:
			o, due, err := lockOwned(ctx, tx, actor.ID, r.Order.ID)
			if err != nil {
				return err
			}
			if !r.Matches(o, due) {
				r.Phase = "stale"
				step = entity.Observation{Tool: "recheck", Source: "系统", Result: "订单已变化或超过支付期限，原方案失效。"}
			} else if cmd == "step" {
				if !slices.Contains(r.Available(), step.Tool) {
					return entity.ErrForbidden
				}
				step.Options = r.Available()
				if len(r.Steps) == 2 {
					r.Phase = "review"
				}
			} else {
				if cmd != "approve" || !actor.Allows(r.Action()) {
					return entity.ErrForbidden
				}
				next, err := o.Next(r.Action(), due)
				if err != nil {
					return err
				}
				if err = transition(ctx, tx, &o, next, actor.Role); err != nil {
					return err
				}
				invalidate = next == "cancelled"
				r.Phase = "done"
				step = entity.Observation{Tool: r.Action(), Source: "买家批准", Result: map[string]string{"cancelled": "订单已取消，库存已回补。", "returning": "已提交整单退货申请，等待客服处理。"}[next]}
			}
		}
		r.Steps = append(r.Steps, step)
		return tx.QueryRow(ctx, "UPDATE agent_runs SET phase=$1,steps=$2,updated_at=clock_timestamp() WHERE id=$3 AND owner_id=$4 RETURNING updated_at", r.Phase, r.Steps, r.ID, actor.ID).Scan(&r.Updated)
	})
	if err == nil && invalidate && s.Invalidate != nil {
		s.Invalidate(ctx)
	}
	return r, err
}
