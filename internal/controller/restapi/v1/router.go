// Package v1 只处理 HTTP 协议。业务层无需导入 Gin，也不返回 HTTP 状态码。
package v1

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"order-service/internal/controller/restapi/v2"
	"order-service/internal/entity"
	"order-service/internal/usecase/assistant"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/order"
)

type handler struct{ service *order.Service }

// New 接受由启动层验证过的演示凭证。请求体不能指定或更改用户身份。
func New(service *order.Service, ping func(context.Context) error, tokens map[string]string, shop *checkout.Service, rank assistant.Rank, search assistant.Search, middleware ...gin.HandlerFunc) http.Handler {
	router := gin.New()
	router.Use(middleware...)
	router.Use(observe, gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) {
		slog.Error("panic recovered", "request_id", c.GetString("request_id"))
		fail(c, 500, "internal_error", "服务异常")
	}))
	router.GET("/livez", func(c *gin.Context) { c.JSON(200, gin.H{"status": "alive"}) })
	router.GET("/readyz", func(c *gin.Context) {
		if ping(c.Request.Context()) != nil {
			fail(c, 503, "not_ready", "数据库尚未就绪")
			return
		}
		c.JSON(200, gin.H{"status": "ready"})
	})
	if shop != nil {
		tools := assistant.Tools{Rank: rank, Search: search, Products: service.Products, Pending: shop.Repository.PendingSummary}
		v2.Register(registerSessions(router, tokens), shop, tools, ping, respondError)
	}
	h := handler{service}
	api := router.Group("/v1", authenticate(tokens))
	api.GET("/products", h.products)
	api.POST("/orders", h.place)
	api.GET("/orders", h.list)
	api.GET("/orders/:id", h.get)
	api.POST("/orders/:id/confirm", h.change(entity.Confirmed))
	api.POST("/orders/:id/cancel", h.change(entity.Cancelled))
	router.NoRoute(func(c *gin.Context) { fail(c, 404, "route_not_found", "接口不存在") })
	return router
}

func authenticate(tokens map[string]string) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, ok := credential(c, tokens)
		if !ok {
			unauthorized(c)
			return
		}
		if actor.Role != entity.Buyer {
			respondError(c, entity.ErrForbidden)
			return
		}
		c.Set("owner", actor.ID)
	}
}

// observe 在请求进入时设置截止时间，让等待行锁的 SQL 也能随请求取消。
func observe(c *gin.Context) {
	start := time.Now()
	budget := 4 * time.Second
	if c.FullPath() == "/v2/assistant/stream" || c.FullPath() == "/v2/agent/runs/:id/:command" {
		budget = 15 * time.Second
	}
	// 从请求派生子 Context，保留客户端断开信号。提前结束时也调用 cancel，释放计时器资源。
	// WithContext 返回新的请求副本，下游拿到的 c.Request.Context() 才会带上同一截止时间。
	ctx, cancel := context.WithTimeout(c.Request.Context(), budget)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	id := rand.Text()
	c.Set("request_id", id)
	c.Header("X-Request-ID", id)
	c.Header("Cache-Control", "no-store")
	c.Next()
	// 只记录路由模板。请求体、查询参数和 Authorization 均不进入访问日志。
	slog.Info("http", "request_id", id, "trace_id", c.Writer.Header().Get("X-Trace-ID"), "method", c.Request.Method, "route", c.FullPath(),
		"status", c.Writer.Status(), "elapsed_ms", time.Since(start).Milliseconds())
}

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"code": code, "message": message, "request_id": c.GetString("request_id")})
}

// 用 errors.Is 识别被多层 fmt.Errorf 包装的业务错误，不把 SQL 细节返回给客户端。
func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, entity.ErrCheckpoint):
		fail(c, 409, "checkpoint_changed", "任务已变化，请刷新任务后再操作")
	case errors.Is(err, entity.ErrRun):
		fail(c, 404, "run_not_found", "任务不存在")
	case errors.Is(err, entity.ErrForbidden):
		fail(c, 403, "forbidden", "当前角色无权执行此操作")
	case errors.Is(err, entity.ErrInvalid):
		fail(c, 400, "invalid_input", "请检查订单号、商品编号、数量、分页参数或幂等键")
	case errors.Is(err, entity.ErrProduct):
		fail(c, 404, "product_not_found", "商品不存在")
	case errors.Is(err, entity.ErrOrder):
		fail(c, 404, "order_not_found", "订单不存在")
	case errors.Is(err, entity.ErrFlashUnavailable):
		fail(c, 503, "flash_unavailable", "活动暂不可用，本地体验请使用 make dev-flash")
	case errors.Is(err, entity.ErrFlashFull):
		fail(c, 409, "flash_full", "当前活动名额已满，请查询已有申请")
	case errors.Is(err, entity.ErrFlashClosed):
		fail(c, 409, "flash_closed", "场次已更新，请刷新后重新确认")
	case errors.Is(err, entity.ErrFlashRate):
		fail(c, 429, "flash_rate", "提交过于频繁，请等 1 秒并查询申请")
	case errors.Is(err, entity.ErrCheckoutBusy):
		c.Header("Retry-After", "1")
		fail(c, http.StatusServiceUnavailable, "checkout_busy", "下单队列已满，请至少等 1 秒再用原请求编号重试")
	case errors.Is(err, entity.ErrStock):
		fail(c, 409, "out_of_stock", "库存不足")
	case errors.Is(err, entity.ErrKey):
		fail(c, 409, "key_conflict", "相同幂等键只能用于同一笔下单请求")
	case errors.Is(err, entity.ErrTransition):
		fail(c, 409, "invalid_transition", "当前订单状态不支持此操作")
	case errors.Is(err, context.DeadlineExceeded), errors.Is(c.Request.Context().Err(), context.DeadlineExceeded):
		fail(c, 504, "timeout", "处理超时，请使用原幂等键重试")
	default:
		slog.Error("request failed", "request_id", c.GetString("request_id"), "err", err)
		fail(c, 500, "internal_error", "服务异常")
	}
}
