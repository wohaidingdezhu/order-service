// Package catalog 给商品列表增加可选 Redis 缓存。下单、支付和库存变动仍以 PostgreSQL 为准。
package catalog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	mathrand "math/rand/v2"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"order-service/internal/entity"
	"order-service/internal/repo"
)

const budget = 120 * time.Millisecond

type Cache struct {
	repo.Orders
	client *redis.Client
	key    string
	group  singleflight.Group
}

func New(orders repo.Orders, addr, password, key string) *Cache {
	c := redis.NewClient(&redis.Options{Addr: addr, Password: password, MaxRetries: -1, DialerRetries: 1,
		DialTimeout: budget, ReadTimeout: budget, WriteTimeout: budget, PoolTimeout: budget,
		ContextTimeoutEnabled: true})
	return &Cache{Orders: orders, client: c, key: key}
}

func (c *Cache) Close() error { return c.client.Close() }

// Products 让同一进程内同时到达的读请求共享一次查询。任一调用方可单独取消等待。
func (c *Cache) Products(ctx context.Context) (repo.Catalog, error) {
	if err := ctx.Err(); err != nil {
		return repo.Catalog{}, err
	}
	ch := c.group.DoChan(c.key, func() (any, error) {
		// 第一位顾客离开时，其他顾客仍要结果。共享查询有自己的超时上限。
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		return c.load(work)
	})
	select {
	case <-ctx.Done():
		return repo.Catalog{}, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return repo.Catalog{}, result.Err
		}
		return result.Val.(repo.Catalog), nil
	}
}

// 首次读取时记住版本。若查询数据库期间发生了扣减，旧快照不能重新覆盖新库存。
const storeIfCurrent = `
if (redis.call('GET', KEYS[2]) or '') ~= ARGV[1] then return 0 end
redis.call('SET',KEYS[1],ARGV[2],'EX',ARGV[3])
return 1`

func (c *Cache) load(ctx context.Context) (repo.Catalog, error) {
	keys := []string{c.key, c.key + ":version"}
	read, cancel := context.WithTimeout(ctx, budget)
	values, err := c.client.MGet(read, keys...).Result()
	cancel()
	if err != nil {
		result, dbErr := c.Orders.Products(ctx)
		result.Source = "BYPASS"
		return result, dbErr
	}
	var items []entity.Product
	if data, ok := values[0].(string); ok && json.Unmarshal([]byte(data), &items) == nil && items != nil {
		return repo.Catalog{Items: items, Source: "HIT"}, nil
	}
	version, _ := values[1].(string)
	result, err := c.Orders.Products(ctx)
	if err != nil {
		return repo.Catalog{}, err
	}
	result.Source = "MISS"
	data, err := json.Marshal(result.Items)
	if err != nil {
		return result, nil
	}
	write, stop := context.WithTimeout(ctx, budget)
	defer stop()
	// 短 TTL 是失效失败时的兜底。加随机偏移，避免同一时间集中到期。
	ttl := 8 + mathrand.IntN(5)
	if err = c.client.Eval(write, storeIfCurrent, keys, version, string(data), ttl).Err(); err != nil {
		result.Source = "BYPASS"
	}
	return result, nil
}

// Invalidate 只能在数据库提交成功后调用。缓存故障不应导致已成功的订单被报告为失败。
func (c *Cache) Invalidate(ctx context.Context) {
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	defer cancel()
	defer c.group.Forget(c.key)
	err := c.client.Eval(work, `
 redis.call('SET',KEYS[2],ARGV[1],'EX',60)
 return redis.call('DEL',KEYS[1])`, []string{c.key, c.key + ":version"}, rand.Text()).Err()
	if err != nil {
		slog.Warn("Redis 失效失败，商品列表将依靠短过期时间刷新")
	}
}

func (c *Cache) Reserve(ctx context.Context, user, key string, input entity.Create) (entity.Order, bool, error) {
	o, created, err := c.Orders.Reserve(ctx, user, key, input)
	if err == nil && created {
		c.Invalidate(ctx)
	}
	return o, created, err
}
func (c *Cache) Transition(ctx context.Context, user string, id int64, next entity.Status) (entity.Order, error) {
	o, err := c.Orders.Transition(ctx, user, id, next)
	if err == nil && next == entity.Cancelled {
		c.Invalidate(ctx)
	}
	return o, err
}
