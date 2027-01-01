# 跟着一笔订单学 Go

第一次接触 Go，先打开[核心实训](https://wohaidingdezhu.github.io/order-service/#go-core)。每次只做一题。点三个步骤，读代码并预测输出，答错时检查自己在哪一步判断错了。通过记录只存在当前浏览器。页面的代码和答案取自 [Go Example 测试](../internal/golab/core_test.go)，构建时提取，浏览器不运行 Go。

## 第一次动手

在项目根目录运行以下命令，使用项目要求的 Go 工具链即可，无需数据库。

```sh
go test -count=1 -v -run '^Example_slice$' ./internal/golab
go test -count=10 -race -run '^TestSharedBasket$' ./internal/usecase/checkout
make go-lab
```

第一条命令比较实际输出和源码末尾的 `// Output: MUG BOOK`，一致时打印 PASS。第二条让 8 个协程复用相同购物车并检查原顺序，重复 10 次。第三条一起运行 12 个示例、请求合并、排队取消和并发下单测试。

## 顺着代码读一遍

| 读到哪里 | 当时的数据与负责的工作 | 答得出来再往下走 |
| --- | --- | --- |
| [路由中间件 observe](../internal/controller/restapi/v1/router.go) | Gin 接到请求，派生带截止时间的 Context，把它放回请求并调用下游 | 客户端断开后，排队者从哪里收到信号？ |
| [用例 Place](../internal/usecase/checkout/checkout.go) | 输入买家、幂等键和购物车。验证、复制、排序，再把内容装进可比较的键 | 把 Basket 按值传入，为什么仍需 Clone？ |
| [在途表 Group.Do](../internal/usecase/inflight/group.go) | 同一键由一个执行者工作，其他人等 done。执行者先写入结果，再关闭通道 | 为什么不持有互斥锁去查数据库？执行者超时后谁能接手？ |
| [排队 enter](../internal/usecase/checkout/admission.go) | 一把锁保护总数、各商品数量和等候名单。整单获准才向下调用 | 取消和唤醒同时发生时，怎么区分退名额与删队列节点？ |
| [仓储 Create](../internal/repo/persistent/checkout/checkout.go) | PostgreSQL 事务查历史订单、锁定库存，写快照、流水和事件，返回订单与是否新建 | 两个 API 进程各有一把 Go 锁，最终由谁防止超卖？ |
| [Agent 决策 choose](../internal/usecase/agent/service.go) | 对照普通下单，推理只抢一个布尔标志，未获得名额时明确记录规则回退 | 为什么这里能用原子操作，购物车多个计数器却要一起加锁？ |

### 复盘一次真实的切片竞态

过去 Place 直接对 `b.Items` 排序。即使复制了 Basket 结构体，两个切片头仍指向同一批元素。单次调用会改写调用方顺序。并发复用同一购物车时，测试中竞态检测器报告读写冲突，位置在排序调用。独立 HTTP 请求一般分别解码，这次复现针对用例层共享输入的场景。

```go
// 通过验证后最多 20 行。Line 目前只有字符串和整数，复制元素足够。
b.Items = slices.Clone(b.Items)
// 每个请求排序自己的数据，再用相同顺序获取数据库行锁。
slices.SortFunc(b.Items, func(a, b entity.Line) int {
    return strings.Compare(a.SKU, b.SKU)
})
```

[回归用例](../internal/usecase/checkout/ownership_test.go)要求仓储看见 BOOK、MUG，调用者仍看见 MUG、BOOK。调用期间，调用者仍应保证原始切片没有其他写入者。竞态检测器只检查实际执行的路径，跨进程事务需要再做 `make stress`。

## 把内存和调度问题分开测

```sh
make go-bench
go test -gcflags='-m=2' ./internal/golab 2>&1 | grep 'moved to heap'
make go-trace
go tool trace -http=127.0.0.1:16061 bin/checkout.trace
```

- **分配**　基准中看每次操作的堆分配字节 B/op 和分配次数 allocs/op。本机 Go 1.27.5、Apple M1 Pro，三轮值路径都是 0 B/op，刻意禁止内联的 retainedID 返回局部地址，三轮都是 8 B/op、1 次分配。编译器给出 `moved to heap: n`。这个实验固定了编译边界，无法推广为所有指针都会逃逸。
- **业务开销**　BenchmarkPlace 复用两件商品，用测试替身代替数据库，三轮分别耗时 1413、1429、1426 ns/op，均为 1504 B/op、6 次分配。它包括验证、排序、请求合并和准入，不能直接外推 HTTP 吞吐。
- **调度**　go-trace 重复执行共享购物车测试，输出调度等待的函数汇总。G 表示 goroutine，M 表示线程，P 是执行普通 Go 代码需要的资源。进入可运行状态后到真正获得执行机会的时间才计入调度等待。查看时间线，分辨等待锁、等待通道和已就绪等待调度的区间。小样本包含测试框架开销。
- **回收**　切片即使只剩两个字节，也可能引用一整块大数组。连续观察稳态负载下多次 GC 后的堆低点，再结合分配与存活对象分析。只看 GC 次数或压测尾部的一张快照，无法证明泄漏。

## 自查

1. 把切片题中的 Clone 在纸上换成普通赋值，预测两个首元素。都变成 BOOK 时，说明两者共享数组。
2. 读 [取消与 panic 测试](../internal/usecase/inflight/group_test.go)。找出等待者何时退出、何时重新竞争，以及执行者异常后由谁清理在途表。
3. 打开[性能诊断](https://wohaidingdezhu.github.io/order-service/#diagnostics)，切换三个阶段。解释为什么平均借出连接少于 12 时，请求仍可能排队。再对照[监控实验](monitoring.md)区分等名额、等连接和等行锁。
