// Package app 把 HTTP、业务和数据库三层组装在一起，也负责按顺序关停它们。
package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/delivery"
	"order-service/internal/infrastructure/catalog"
	flashredis "order-service/internal/infrastructure/flash"
	"order-service/internal/infrastructure/knowledge"
	"order-service/internal/infrastructure/monitor"
	"order-service/internal/infrastructure/ollama"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/assistant"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/flash"
	"order-service/internal/usecase/order"
	"order-service/migrations"
)

func Run(ctx context.Context, args []string) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("缺少 DATABASE_URL，请先执行 make dev")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return errors.New("DATABASE_URL 格式错误")
	}
	// pgx 在创建连接池时识别追踪接口。监控关闭时不安装钩子，日常请求不做额外计时。
	metricsAddr := os.Getenv("METRICS_ADDR")
	var timings *monitor.Timings
	if metricsAddr != "" && len(args) == 0 {
		timings = monitor.NewTimings()
		cfg.ConnConfig.Tracer = timings
	}
	cfg.MaxConns = 12
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.New("无法初始化数据库连接池")
	}
	defer db.Close()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err = db.Ping(startup); err != nil {
		return errors.New("连接数据库失败，请检查 DATABASE_URL 和数据库状态")
	}
	if len(args) > 0 {
		switch args[0] {
		case "migrate", "demo":
			return migrations.Apply(startup, db, args[0] == "demo")
		default:
			return errors.New("可用子命令为 migrate 或 demo")
		}
	}
	// 就绪检查还要确认业务表可读，防止空数据库被误判为可用。
	ready := func(ctx context.Context) error {
		_, err := db.Exec(ctx, "SELECT (SELECT id FROM agent_runs LIMIT 1), o.id, p.stock, c.id, r.points, e.actor_role FROM orders o, products p, checkouts c, order_receipts r, order_outbox e LIMIT 0")
		return err
	}
	if err = ready(startup); err != nil {
		return errors.New("订单表未就绪，请执行 make migrate-up")
	}
	tokens := map[string]string{"alice": os.Getenv("ALICE_TOKEN"), "bob": os.Getenv("BOB_TOKEN"), "merchant": os.Getenv("MERCHANT_TOKEN"), "support": os.Getenv("SUPPORT_TOKEN")}
	seen := make(map[string]bool)
	for _, token := range tokens {
		if len(token) < 32 || seen[token] {
			return errors.New("需要四个独立的演示凭证，每个至少 32 字节，请运行 make dev")
		}
		seen[token] = true
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18080"
	}
	gin.SetMode(gin.ReleaseMode)
	orders := persistent.New(db)
	shop := shopdb.Store{DB: db}
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		cache := catalog.New(orders, addr, os.Getenv("REDIS_PASSWORD"), "shiwu:products:v1")
		defer cache.Close()
		orders = cache
		shop.Invalidate = cache.Invalidate
	}
	// Schedule 和消息消费者共享仓储。所有字段都在启动第一个 goroutine 前装配完成。
	if timings != nil {
		shop.OnSettled = timings.Settled
	}
	service := order.New(orders)
	// 请求的 Context 会随客户端断开而取消，后台工作要跟随整个服务的生命周期。
	// defer 后注册先执行，所以先发出取消信号、等协程退出，最后才执行 db.Close。
	worker, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() { defer close(finished); shop.Schedule(worker) }()
	defer func() { stop(); <-finished }()
	var rank assistant.Rank
	if os.Getenv("SHOP_LOCAL_MODEL") == "1" {
		rank = ollama.Rank
	}
	var search assistant.Search
	if os.Getenv("SHOP_GUIDE") == "1" {
		kb, err := knowledge.Open(ctx, assistant.Documents())
		if err != nil {
			return err
		}
		defer kb.Close()
		search = kb.Search
	}
	shopService := &checkout.Service{Repository: shop}
	if timings != nil {
		shopService.OnAttempt = timings.Checkout
		shopService.OnPlan = timings.AgentPlan
	}
	var guard monitor.Breaker
	if os.Getenv("SHOP_FLASH") == "1" {
		addr, url := os.Getenv("REDIS_ADDR"), os.Getenv("AMQP_URL")
		if addr == "" || url == "" {
			return errors.New("请使用 make dev-flash 配置活动服务")
		}
		if _, err = db.Exec(ctx, "SELECT id FROM flash_claims LIMIT 0"); err != nil {
			return errors.New("请运行 make migrate-up 升级活动表")
		}
		seats := flashredis.New(addr, os.Getenv("REDIS_PASSWORD"), "shiwu:flash:mug:v1")
		defer seats.Client.Close()
		guard = seats
		shopService.Flash = &flash.Service{Store: shop, Seats: seats}
		// 本机单命令演示独立队列。退出时先停消费，再关闭 Redis 和数据库。
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			delivery.FlashPipeline(shopService.Flash, delivery.FlashQueue).Run(worker, url)
		}()
		defer func() { stop(); <-finished }()
	}
	if os.Getenv("SHOP_LOCAL_MODEL") == "1" {
		shopService.Plan = ollama.Plan
		shopService.ModelReady = ollama.Ready
	} else if os.Getenv("SHOP_LOCAL_MODEL") == "lab" {
		shopService.Plan = ollama.LabPlan
		shopService.ModelReady = ollama.LabReady
	}
	// 监控默认关闭。Compose 只在其内部网络中开放指标端口。
	var middleware []gin.HandlerFunc
	if timings != nil {
		if os.Getenv("SHOP_JAEGER") == "1" {
			provider, err := monitor.LabProvider(ctx)
			if err != nil {
				return errors.New("无法初始化本机追踪")
			}
			middleware = append(middleware, monitor.TraceRequests(provider))
			// 退出时请求 Context 已取消，给最后一批跨度独立的发送期限。
			defer func() {
				flush, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if provider.Shutdown(flush) != nil {
					slog.Warn("追踪导出未完成")
				}
			}()
		}
		metrics := monitor.New(db, shopService, guard)
		metrics.RegisterTimings(timings)
		middleware = append(middleware, metrics.Middleware)
		listener, err := net.Listen("tcp", metricsAddr)
		if err != nil {
			return err
		}
		admin := &http.Server{Handler: metrics.Handler(), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second}
		go func() {
			if err := admin.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("监控监听失败", "error", err)
			}
		}()
		sampled := make(chan struct{})
		go func() { defer close(sampled); metrics.Run(worker, db) }()
		defer func() { stop(); _ = admin.Close(); <-sampled }()
	}
	router := v1.New(service, ready, tokens, shopService, rank, search, middleware...)
	srv := &http.Server{Addr: addr, Handler: router, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: 18 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	return serve(ctx, srv)
}

func serve(ctx context.Context, srv *http.Server) error {
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	// 缓冲容量为 1。若 select 先选中取消分支，Serve 仍能发出唯一的退出结果并结束。
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	slog.Info("订单服务启动", "addr", listener.Addr().String())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		// 停止接收新请求，等待正在下单的事务结束，再由 Run 关闭数据库连接池。
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return err
		}
		return nil
	}
}
