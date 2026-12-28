// 独立的消息进程。关掉它不会中断下单，待处理事件仍留在 PostgreSQL 中。
package main

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"log/slog"
	"order-service/internal/delivery"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	dsn, url := os.Getenv("DATABASE_URL"), os.Getenv("AMQP_URL")
	if dsn == "" || url == "" {
		slog.Error("请用 make worker 配置数据库与 RabbitMQ")
		os.Exit(1)
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		slog.Error("数据库连接配置无效")
		os.Exit(1)
	}
	defer db.Close()
	delivery.Run(ctx, db, url)
}
