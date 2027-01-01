// Package checkout 组织多商品结算流程，和单商品教学版共享库存。
package checkout

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"order-service/internal/entity"
	"order-service/internal/usecase/agent"
	"order-service/internal/usecase/flash"
	"order-service/internal/usecase/inflight"
)

// Repository 由消费方声明。生产环境传入 PostgreSQL Store，单元测试可以传入内存替身。
// Go 按方法集判断是否实现接口，无需在 Store 上声明 implements。
type Repository interface {
	agent.Store
	PendingSummary(context.Context, string) (int64, int64, error)
	Create(context.Context, string, string, entity.Basket) (entity.Checkout, bool, error)
	PendingTasks(context.Context, string, entity.TaskQuery) (entity.TaskPage, error)
	Change(context.Context, entity.Actor, int64, string) (entity.Checkout, error)
	List(context.Context, string, int64, string, int) (entity.CheckoutPage, error)
}

// 商品编号不能为空，固定数组的空尾不会与有效购物车混淆。相同幂等键下的不同内容必须交给数据库判断冲突。
type placement struct {
	owner, key, coupon string
	items              [20]entity.Line
}

// Service 内含互斥锁，开始使用后不能复制。各请求通过同一指针共享准入队列和在途表。
type Service struct {
	Flash      *flash.Service
	gate       admission
	pending    inflight.Group[placement, entity.Checkout]
	Repository Repository
	Plan       agent.Planner
}

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var skuPattern = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)

func (s *Service) Place(ctx context.Context, actor entity.Actor, key string, b entity.Basket) (entity.Checkout, bool, error) {
	if !actor.Allows("place") {
		return entity.Checkout{}, false, entity.ErrForbidden
	}
	if !keyPattern.MatchString(key) || len(b.Items) == 0 || len(b.Items) > 20 || (b.Coupon != "" && b.Coupon != "SAVE10") {
		return entity.Checkout{}, false, entity.ErrInvalid
	}
	// Basket 按值传参只复制切片头。直接排序会改写调用者的底层数组，并发重试会产生数据竞争。
	// Line 只含 string 和 int，浅拷贝即可隔离。若以后加入可变嵌套切片，需要重新检查。
	b.Items = slices.Clone(b.Items)
	// 统一按 SKU 排序，避免甲先锁 A 再锁 B、乙先锁 B 再锁 A。
	slices.SortFunc(b.Items, func(a, b entity.Line) int { return strings.Compare(a.SKU, b.SKU) })
	for i, item := range b.Items {
		if !skuPattern.MatchString(item.SKU) || item.Quantity < 1 || item.Quantity > 100 || (i > 0 && b.Items[i-1].SKU == item.SKU) {
			return entity.Checkout{}, false, entity.ErrInvalid
		}
	}
	id := placement{owner: actor.ID, key: key, coupon: b.Coupon}
	// 切片不能直接用作 map 的键。将最多 20 行复制进可比较的定长数组，
	// 让顺序不同但内容相同的重试命中同一条在途记录。
	copy(id.items[:], b.Items)
	var created bool
	order, leader, err := s.pending.Do(ctx, id, func() (entity.Checkout, error) {
		// 已合并的重试者共享结果，不重复排队。任何退出路径都归还整单名额。
		if err := s.gate.enter(ctx, b.Items); err != nil {
			return entity.Checkout{}, err
		}
		defer s.gate.leave(b.Items)
		o, fresh, e := s.Repository.Create(ctx, actor.ID, key, b)
		created = fresh
		return o, e
	})
	// 同一波只有执行插入的请求能得到 201，复用成功结果的重试者得到 200。
	return order, leader && created, err
}

// Page 的筛选范围只影响订单列表。标签上的数量始终统计当前用户全部订单。
func (s *Service) Page(ctx context.Context, actor entity.Actor, before int64, status string, limit int) (entity.CheckoutPage, error) {
	if !actor.Allows("list") {
		return entity.CheckoutPage{}, entity.ErrForbidden
	}
	if before < 0 || limit < 1 || limit > 50 {
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
	switch status {
	case "", "pending", "paid", "shipped", "completed", "expired", "cancelled", "returning", "refunded":
		return s.Repository.List(ctx, actor.ID, before, status, limit)
	default:
		return entity.CheckoutPage{}, entity.ErrInvalid
	}
}

// Apply 在查库前检查角色，防止越权请求利用不同的状态码猜测订单是否存在。
func (s *Service) Apply(ctx context.Context, actor entity.Actor, id int64, action string) (entity.Checkout, error) {
	if !actor.Allows(action) {
		return entity.Checkout{}, entity.ErrForbidden
	}
	return s.Repository.Change(ctx, actor, id, action)
}

func (s *Service) Tasks(ctx context.Context, actor entity.Actor, q entity.TaskQuery) (entity.TaskPage, error) {
	status := actor.TaskStatus()
	if status == "" {
		return entity.TaskPage{}, entity.ErrForbidden
	}
	if q.Limit < 1 || q.Limit > 50 || q.After < 0 || q.ID < 0 || (q.After > 0 && q.ID > 0) {
		return entity.TaskPage{}, entity.ErrInvalid
	}
	return s.Repository.PendingTasks(ctx, status, q)
}
