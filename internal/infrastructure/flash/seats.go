// Package flash 用 Redis Lua 跨进程限制提交频率并原子预占当日活动名额。
package flash

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"order-service/internal/entity"
)

type Seats struct {
	guard  breaker
	Client *redis.Client
	Prefix string
}

func New(addr, password, prefix string) *Seats {
	return &Seats{Client: redis.NewClient(&redis.Options{Addr: addr, Password: password, MaxRetries: -1, DialerRetries: 1, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, ContextTimeoutEnabled: true}), Prefix: prefix}
}

// 两个键共享场次标签。使用 Redis 自己的时钟，多个 API 实例不会各算一份额度。
// ZSET 的成员是买家，分数为租约截止时间。进程在写库前退出时，过期名额可再次使用。
var reserve = redis.NewScript(`
local hits=redis.call('INCR',KEYS[2])
if hits==1 then redis.call('EXPIRE',KEYS[2],1) end
if hits>5 then return -1 end
local now=tonumber(redis.call('TIME')[1])
redis.call('ZREMRANGEBYSCORE',KEYS[1],'-inf',now)
if redis.call('ZSCORE',KEYS[1],ARGV[1]) then return 1 end
if redis.call('ZCARD',KEYS[1])>=tonumber(ARGV[2]) then return 0 end
redis.call('ZADD',KEYS[1],now+150,ARGV[1])
redis.call('EXPIRE',KEYS[1],172800)
return 1`)

func (s *Seats) key(round string) string { return s.Prefix + ":{" + round + "}" }

func (s *Seats) Reserve(ctx context.Context, round, owner string) error {
	return s.guard.do(ctx, func() error { return s.reserve(ctx, round, owner) })
}

func (s *Seats) reserve(ctx context.Context, round, owner string) error {
	key := s.key(round)
	n, err := reserve.Run(ctx, s.Client, []string{key, key + ":rate:" + owner}, owner, entity.FlashQuota).Int()
	if err != nil {
		return entity.ErrFlashUnavailable
	}
	switch n {
	case -1:
		return entity.ErrFlashRate
	case 0:
		return entity.ErrFlashFull
	}
	return nil
}

// 确认或补偿都按买家操作，重复执行不会额外增加名额。
var settle = redis.NewScript(`
if ARGV[2]=='ordered' then
    redis.call('ZADD',KEYS[1],tonumber(redis.call('TIME')[1])+172800,ARGV[1])
    redis.call('EXPIRE',KEYS[1],172800)
else
    redis.call('ZREM',KEYS[1],ARGV[1])
end
return 1`)

func (s *Seats) Settle(ctx context.Context, c entity.FlashClaim) error {
	return settle.Run(ctx, s.Client, []string{s.key(c.Round)}, c.Owner, c.Phase).Err()
}
