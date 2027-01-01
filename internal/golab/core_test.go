// Package golab 把学习页上的代码交给 go test 校验。每个 Example 的最后一行是可核验的输出。
package golab

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

// 页面按 Example 名定位，展示函数体与 go test 使用的预期输出。
func Example_value() {
	stock := 3
	snapshot := stock // 复制整数，快照独立
	p := &stock       // 保存原库存的地址
	*p -= 1           // 通过指针修改原值
	fmt.Println(stock, snapshot)
	// Output: 2 3
}

func Example_slice() {
	cart := []string{"MUG", "BOOK"}
	copyOfCart := slices.Clone(cart) // 新的底层数组
	slices.Sort(copyOfCart)          // 只改变副本
	fmt.Println(cart[0], copyOfCart[0])
	// Output: MUG BOOK
}

func Example_interface() {
	var p *int
	var repo any = p // 接口里仍有动态类型 *int
	fmt.Println(p == nil, repo == nil)
	// Output: true false
}

func Example_map() {
	var seats map[string]int
	n, ok := seats["MUG"] // 读 nil map 是安全的
	seats = make(map[string]int)
	seats["MUG"]++ // 写入前必须初始化
	fmt.Println(n, ok, seats["MUG"])
	// Output: 0 false 1
}

func Example_defer() {
	n := 1
	defer fmt.Println(n)                 // 注册时求参数值
	defer func() { fmt.Print(n, " ") }() // 闭包执行时读 n
	n = 2
	// Output: 2 1
}

func Example_errors() {
	cause := errors.New("库存不足")
	err := fmt.Errorf("提交失败: %w", cause)
	// 直接相等和沿错误链查找是两种判断
	fmt.Println(err == cause, errors.Is(err, cause))
	// Output: false true
}

func Example_context() {
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{}) // 当前没有人放行
	cancel()
	select {
	case <-ready:
		fmt.Println("已放行")
	case <-ctx.Done():
		fmt.Println(ctx.Err())
	}
	// Output: context canceled
}

func Example_channel() {
	done := make(chan struct{})
	var id int
	go func() {
		id = 42
		close(done) // 写结果后广播
	}()
	_, open := <-done // 等到通道关闭再读结果
	fmt.Println(id, open)
	// Output: 42 false
}

func Example_mutex() {
	var wg sync.WaitGroup
	var mu sync.Mutex
	stock := 1
	for range 8 {
		wg.Go(func() {
			mu.Lock()
			defer mu.Unlock()
			if stock > 0 {
				stock--
			} // 检查与扣减不可分割
		})
	}
	wg.Wait() // 等所有访问结束后读
	fmt.Println(stock)
	// Output: 0
}

func Example_atomic() {
	var count atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { count.Add(1) }) // 只更新一个计数器
	}
	wg.Wait()
	fmt.Println(count.Load())
	// Output: 8
}

func Example_scheduler() {
	// 参数为 0 时只读取当前可并行执行 Go 代码的 P 数量
	parallel := runtime.GOMAXPROCS(0)
	done := make(chan int)
	go func() { done <- 7 }() // 新建一个 G，等待调度
	fmt.Println(parallel >= 1, <-done)
	// Output: true 7
}

func Example_memory() {
	big := make([]byte, 4096)
	view := big[:2] // 小窗口仍引用整块大数组
	kept := slices.Clone(view)
	view[0] = 1
	fmt.Println(len(view), cap(view), kept[0])
	// Output: 2 4096 0
}

// 返回的地址在函数外仍有效。禁止内联是为了固定本实验的编译边界。
//
//go:noinline
func retainedID(n int) *int { return &n }

// 比较相同用途的两条路径，基准中不打印日志，避免把格式化开销算成业务开销。
func BenchmarkSnapshot(b *testing.B) {
	b.Run("value", func(b *testing.B) {
		for b.Loop() {
			n := 42
			runtime.KeepAlive(n)
		}
	})
	b.Run("retainedPointer", func(b *testing.B) {
		for b.Loop() {
			p := retainedID(42)
			runtime.KeepAlive(p)
		}
	})
}
