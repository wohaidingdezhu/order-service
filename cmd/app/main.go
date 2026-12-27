// 命令 app 启动订单服务，或执行一次数据库迁移。
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"order-service/internal/app"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, os.Args[1:]); err != nil {
		slog.Error("启动或运行失败", "error", err)
		os.Exit(1)
	}
}
