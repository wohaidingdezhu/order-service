# 从一次库存查询学 Redis

商品页展示的是某个时刻的库存。下单时，PostgreSQL 在事务里检查库存并扣减。Redis 只留一份可以随时丢弃的商品列表副本。先查缓存，未命中时再查数据库并尝试写回，这个读法叫 Cache Aside。

## 先猜，再点

打开[学习地图](https://wohaidingdezhu.github.io/order-service/#learn)的缓存实验。第一次查询显示 10 件，第二次仍是 10 件。猜一下此时数据库被查询了几次。再购买 1 件并重新查询，应显示 9 件，累计回源 2 次。

反例练习先重置，依次点「查询库存 → 停用 Redis → 购买 1 件 → 恢复 Redis → 查询库存」。数据库只剩 9 件，缓存却还显示 10 件，因为停机期间的删除失败了。点「模拟过期 → 查询库存」后两个数字应该一致。网页用按钮控制时间，实验不写入购物车和订单。

## 再观察真实请求

先启动 Docker。若正在运行普通版 API，先停止该进程，两个版本使用同一端口。

1. 在项目根目录执行 `make dev-cache`。首次运行生成本机专用的 `.env.cache`，并启动 PostgreSQL、Redis 和 API。
2. 另开终端执行 `cd web && npm ci && npm run dev`，打开 [本机学习地图](http://127.0.0.1:5177/#learn)。连续两次点「读取本机接口」。页面本身会加载商品，第一次点击也可能已经命中。
3. 在商店买一本手册，检查库存是否少了 1 件。取消待支付订单后再查，库存应该恢复。用浏览器的网络面板观察 `GET /v1/products` 的响应头 `X-Catalog-Source`。

也可以在项目根目录直接运行以下命令。令牌只供本机使用。

```bash
source .env
for i in 1 2; do
  curl -fsSi -H "Authorization: Bearer $ALICE_TOKEN" "http://$HTTP_ADDR/v1/products" | grep -i x-catalog-source
done
```

| 响应头 | 这次读取发生了什么 |
| --- | --- |
| POSTGRES | 普通版 `make dev` 直接访问数据库 |
| MISS | 缓存缺失或无法解析，从数据库读取。并发写入可能阻止旧结果写回 |
| HIT | 从 Redis 取出商品列表 |
| BYPASS | 缓存读写失败，使用数据库结果 |

## 调用顺序与常见错误

1. [启动层](../internal/app/app.go)根据 REDIS_ADDR 选择是否启用缓存，把商品仓储和失效函数分别传给两个版本的接口。只有公开商品共用列表，个人订单和令牌不放入缓存。
2. [Gin 控制器](../internal/controller/restapi/v1/order.go)将请求上下文传到业务层，拿到商品列表和来源。正文保持原来的数组格式，来源单独放到响应头。
3. [缓存层](../internal/infrastructure/catalog/cache.go)用 singleflight 合并单进程内同一时刻的查询。每个请求都可以独立取消，共享任务最多运行 3 秒，单次 Redis 操作设置 120 毫秒预算。
4. [订单仓储](../internal/repo/persistent/checkout/checkout.go)在预扣、取消、超时和退款的事务成功后通知缓存层。先删缓存再提交会留下空隙，其他请求可能读到提交前的库存并重新写入。
5. 提交后删除也有一种竞态。读请求 A 在库存为 10 时查库，写请求 B 把库存改成 9 并删除缓存，最后 A 才尝试写回 10。这里用 Lua 在删除时更换版本标识。A 必须在 Redis 里原子比较版本再写回。版本变化时拒绝回填，A 自己仍可能拿到旧快照。失效后新请求也不会继续等待 A。

```go
// 只有新订单成功提交后才清缓存。幂等重试没有再次扣减库存。
if created && s.Invalidate != nil {
    s.Invalidate(ctx)
}
```

运行 `make cache-test`，对照[测试源码](../integration-test/cache_test.go)。32 个并发冷读应只执行一次商品列表 SQL。慢查询测试用两个 channel 控制先后顺序，最后必须命中 9 件。故障测试连接不可用端口，仍应能下单和取消。测试使用独立的数据库 schema 和随机缓存键。

实际缓存随机保留 8 至 12 秒，版本标识保留 60 秒。数据库提交后进程退出或 Redis 不可用都可能漏掉失效，这时靠短期过期后重新读取。这里只缓存固定的小商品列表，大目录需要分页。跨实例请求合并、任意商品编号的空结果缓存和分布式锁留作后续实验。停止各终端后执行 `make compose-down`，保留订单数据卷。
