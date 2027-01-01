// Package checkout 持久化整张订单。每次写操作要同时维护商品库存、库存流水和业务事件。
package checkout

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"order-service/internal/entity"
)

type Store struct {
	DB *pgxpool.Pool
	// 由启动层注入，未启用缓存时保持为空。
	Invalidate func(context.Context)
	// 只在首次结算后通知观察者，传入终态和用时秒数。
	OnSettled func(string, float64)
}

const cols = "id,items,coupon,total_cents,status,created_at,expires_at"

func scan(r pgx.Row) (entity.Checkout, error) {
	var o entity.Checkout
	err := r.Scan(&o.ID, &o.Items, &o.Coupon, &o.Total, &o.Status, &o.Created, &o.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, entity.ErrOrder
	}
	return o, err
}

// List 先按用户与游标截取当前页，再汇总本页事件。状态数量和页面使用同一个查询快照。
// 比请求多取一条，恰好装满最后一页时就不用再请求空页。
func (s Store) List(ctx context.Context, user string, before int64, status string, limit int) (entity.CheckoutPage, error) {
	const query = `
 WITH selected AS (
   SELECT id,items,coupon,total_cents,status,created_at,expires_at
   FROM checkouts WHERE owner_id=$1 AND ($2::bigint=0 OR id<$2) AND ($3::text='' OR status=$3)
   ORDER BY id DESC LIMIT $4
 ), totals AS (
   SELECT status,count(*) AS n FROM checkouts WHERE owner_id=$1 GROUP BY status
 ), rows AS (
   SELECT s.*, COALESCE((
     SELECT jsonb_agg(jsonb_build_object('event_id',o.event_id,'status',o.status,'actor_role',o.actor_role,
       'created_at',o.created_at,'sent_at',o.sent_at,'attempts',o.attempts,
       'received_at',r.received_at,'points',coalesce(r.points,0)) ORDER BY o.event_id)
     FROM order_outbox o LEFT JOIN order_receipts r USING(event_id)
     WHERE o.checkout_id=s.id
   ),'[]') AS events FROM selected s
 )
 SELECT coalesce((SELECT jsonb_agg(rows ORDER BY id DESC) FROM rows),'[]'),
        coalesce((SELECT jsonb_object_agg(status,n) FROM totals),'{}')`
	var page entity.CheckoutPage
	err := s.DB.QueryRow(ctx, query, user, before, status, limit+1).Scan(&page.Items, &page.Counts)
	if err != nil {
		return page, fmt.Errorf("订单分页: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.Next = page.Items[limit-1].ID
	}
	return page, nil
}

// Create 先对用户和请求键加事务锁，重试时优先读历史价格快照。
// 商品锁也按固定顺序获取，跨进程仍由数据库统一仲裁。
func (s Store) Create(ctx context.Context, user, key string, b entity.Basket) (entity.Checkout, bool, error) {
	var result entity.Checkout
	var created bool
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// 合并一次网络往返，但保留两条 SQL。在 READ COMMITTED 下，等到锁后第二条语句才能看到前一个事务的提交。
		var batch pgx.Batch
		batch.Queue("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", user+":"+key)
		batch.Queue("SELECT "+cols+" FROM checkouts WHERE owner_id=$1 AND request_key=$2", user, key)
		results := tx.SendBatch(ctx, &batch)
		if _, err := results.Exec(); err != nil {
			results.Close()
			return err
		}
		old, err := scan(results.QueryRow())
		if closeErr := results.Close(); closeErr != nil {
			return closeErr
		}
		if err == nil {
			if old.Coupon != b.Coupon || len(old.Items) != len(b.Items) {
				return entity.ErrKey
			}
			for i, line := range b.Items {
				if old.Items[i].Line != line {
					return entity.ErrKey
				}
			}
			result = old
			return nil
		}
		if !errors.Is(err, entity.ErrOrder) {
			return err
		}
		// 一次取回并按与 Go 相同的字节序锁定全部商品。避免多商品逐行往返，
		// 库存不足时在创建订单号之前退出。实际扣减仍保留条件 UPDATE。
		skus := make([]string, len(b.Items))
		for i, line := range b.Items {
			skus[i] = line.SKU
		}
		rows, err := tx.Query(ctx, `SELECT sku,price_cents,stock FROM products WHERE sku=ANY($1) ORDER BY sku COLLATE "C" FOR UPDATE`, skus)
		if err != nil {
			return err
		}
		type locked struct {
			SKU   string
			Price int64
			Stock int
		}
		products, err := pgx.CollectRows(rows, pgx.RowToStructByPos[locked])
		if err != nil {
			return err
		}
		if len(products) != len(b.Items) {
			return entity.ErrProduct
		}
		items := make([]entity.Snapshot, len(b.Items))
		var total int64
		short := false
		for i, line := range b.Items {
			p := products[i]
			if p.SKU != line.SKU {
				return entity.ErrInvalid
			}
			short = short || p.Stock < line.Quantity
			items[i] = entity.Snapshot{Line: line, UnitPrice: p.Price}
			total += int64(line.Quantity) * p.Price
		}
		if b.Coupon == "SAVE10" {
			if total < 10000 {
				return entity.ErrInvalid
			}
			total -= 1000
		}
		// 保持参数校验在库存错误之前，与原接口一致。
		if short {
			return entity.ErrStock
		}
		result, err = insertCheckout(ctx, tx, user, key, items, b.Coupon, total)
		created = err == nil
		return err
	})
	if err != nil {
		return entity.Checkout{}, false, fmt.Errorf("checkout: %w", err)
	}
	if created && s.Invalidate != nil {
		s.Invalidate(ctx)
	}
	return result, created, nil
}

// 普通下单与秒杀共用落单逻辑。调用者必须先锁定商品，金额来自服务端价格快照。
func insertCheckout(ctx context.Context, tx pgx.Tx, user, key string, items []entity.Snapshot, coupon string, total int64) (entity.Checkout, error) {
	result, err := scan(tx.QueryRow(ctx, "INSERT INTO checkouts(owner_id,request_key,items,coupon,total_cents) VALUES($1,$2,$3,$4,$5) RETURNING "+cols, user, key, items, coupon, total))
	if err != nil {
		return entity.Checkout{}, err
	}
	return result, record(ctx, tx, result, entity.Buyer)
}

func record(ctx context.Context, tx pgx.Tx, o entity.Checkout, actor entity.Role) error {
	// 支付时已经预扣过，只有下单、关闭、退款动作会改变库存。
	if o.Status == "pending" || o.Status == "expired" || o.Status == "cancelled" || o.Status == "refunded" {
		for _, line := range o.Items {
			delta := line.Quantity
			if o.Status == "pending" {
				delta = -delta
			}
			tag, err := tx.Exec(ctx, "UPDATE products SET stock=stock+$1 WHERE sku=$2 AND stock+$1>=0", delta, line.SKU)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return entity.ErrStock
			}
			if _, err = tx.Exec(ctx, "INSERT INTO inventory_log(checkout_id,sku,change,reason) VALUES($1,$2,$3,$4)", o.ID, line.SKU, delta, o.Status); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(ctx, "INSERT INTO order_outbox(checkout_id,status,actor_role) VALUES($1,$2,$3)", o.ID, o.Status, actor)
	return err
}

// 两条查询共用角色过滤。按编号查也不能绕过状态限制，参数始终由 pgx 绑定。
func (s Store) PendingTasks(ctx context.Context, status string, q entity.TaskQuery) (entity.TaskPage, error) {
	const base = `SELECT id,items,total_cents,status FROM checkouts
        WHERE status IN ('paid','returning') AND status=$1 AND `
	predicate, value := "id>$2", q.After
	if q.ID > 0 {
		predicate, value = "id=$2", q.ID
	}
	rows, err := s.DB.Query(ctx, base+predicate+" ORDER BY id LIMIT $3", status, value, q.Limit+1)
	if err != nil {
		return entity.TaskPage{}, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entity.Task])
	if err != nil {
		return entity.TaskPage{}, err
	}
	page := entity.TaskPage{Items: items}
	// 多读一条来判断有无下一页。游标必须取最后展示的行，否则下一页会少一条。
	if len(items) > q.Limit {
		page.Items = items[:q.Limit]
		page.Next = items[q.Limit-1].ID
	}
	return page, nil
}

func (s Store) Change(ctx context.Context, actor entity.Actor, id int64, action string) (entity.Checkout, error) {
	if !actor.Allows(action) {
		return entity.Checkout{}, entity.ErrForbidden
	}
	var o entity.Checkout
	var stockChanged bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		// 买家必须匹配订单归属。员工只可访问待处理状态与刚完成状态，后者用于幂等重试。
		if status := actor.TaskStatus(); status != "" {
			final := map[string]string{"paid": "shipped", "returning": "refunded"}[status]
			o, err = scan(tx.QueryRow(ctx, "SELECT "+cols+" FROM checkouts WHERE id=$1 AND status IN ($2,$3) FOR UPDATE", id, status, final))
		} else {
			o, err = scan(tx.QueryRow(ctx, "SELECT "+cols+" FROM checkouts WHERE owner_id=$1 AND id=$2 FOR UPDATE", actor.ID, id))
		}
		if err != nil {
			return err
		}
		// 获得行锁后再读数据库时钟，防止等待锁期间超过支付期限。
		var due bool
		if err = tx.QueryRow(ctx, "SELECT clock_timestamp()>=$1::timestamptz", o.Expires).Scan(&due); err != nil {
			return err
		}
		next, err := o.Next(action, due)
		if err != nil || next == o.Status {
			return err
		}
		stockChanged = next == "cancelled" || next == "expired" || next == "refunded"
		return transition(ctx, tx, &o, next, actor.Role)
	})
	if err == nil && stockChanged && s.Invalidate != nil {
		s.Invalidate(ctx)
	}
	return o, err
}

// transition 共用订单写入路径，调用方已锁定订单并通过 Next 校验。
func transition(ctx context.Context, tx pgx.Tx, o *entity.Checkout, next string, role entity.Role) error {
	o.Status = next
	if _, err := tx.Exec(ctx, "UPDATE checkouts SET status=$1 WHERE id=$2", next, o.ID); err != nil {
		return err
	}
	if next == "expired" {
		role = entity.Scheduler
	}
	return record(ctx, tx, *o, role)
}

// Expire 只扫描已到期记录。实际更新仍经过 Change 的行锁和状态校验。
func (s Store) Expire(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, "SELECT owner_id,id FROM checkouts WHERE status='pending' AND expires_at<=now() ORDER BY expires_at LIMIT 100")
	if err != nil {
		return err
	}
	type task struct {
		Owner string
		ID    int64
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if _, err = s.Change(ctx, entity.Actor{ID: t.Owner, Role: entity.Scheduler}, t.ID, "expire"); err != nil && !errors.Is(err, entity.ErrTransition) {
			return err
		}
	}
	return nil
}

func (s Store) Schedule(ctx context.Context) {
	timer := time.NewTicker(10 * time.Second)
	defer timer.Stop()
	for {
		batch, cancel := context.WithTimeout(ctx, 8*time.Second)
		if err := s.Expire(batch); err != nil && ctx.Err() == nil {
			slog.Error("超时关单失败", "err", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

// PendingSummary 只返回当前账号未过期的待支付笔数和金额。定时关单前也不计入过期订单。
func (s Store) PendingSummary(ctx context.Context, owner string) (int64, int64, error) {
	var count, cents int64
	err := s.DB.QueryRow(ctx, `SELECT count(*),coalesce(sum(total_cents),0)::bigint
        FROM checkouts WHERE owner_id=$1 AND status='pending' AND expires_at>now()`, owner).Scan(&count, &cents)
	return count, cents, err
}
