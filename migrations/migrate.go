// Package migrations 把 SQL 编入二进制，运行时无需依赖工作目录。
package migrations

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed 001_orders.up.sql
var initial string

//go:embed 002_checkout.up.sql
var checkout string

//go:embed 003_delivery.up.sql
var delivery string

//go:embed 004_roles.up.sql
var roles string

//go:embed 005_agent.up.sql
var runs string

//go:embed 006_flash.up.sql
var flash string

//go:embed demo.sql
var demo string

// Apply 仅由迁移命令和集成测试调用。表结构、版本号和可选样例数据一起提交。
func Apply(ctx context.Context, db *pgxpool.Pool, seed bool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// 事务级咨询锁让同时启动的迁移命令排队。提交或回滚时数据库自动释放锁。
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(27182818)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS order_schema_versions (version int PRIMARY KEY)"); err != nil {
			return err
		}
		for i, sql := range []string{initial, checkout, delivery, roles, runs, flash} {
			version := i + 1
			tag, err := tx.Exec(ctx, "INSERT INTO order_schema_versions(version) VALUES($1) ON CONFLICT DO NOTHING", version)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, sql); err != nil {
				return fmt.Errorf("migration %d: %w", version, err)
			}
		}
		if seed {
			_, err := tx.Exec(ctx, demo)
			return err
		}
		return nil
	})
}
