package checkout

import (
	"fmt"
	"testing"
)

// BenchmarkAdmissionRelease 重现抢购时的稳定队列。每次放行一人，立刻在队尾补一人。
// 直接布置等待中的票据，隔离互斥锁内的队列工作，不把调度、网络或 SQL 算进来。
func BenchmarkAdmissionRelease(b *testing.B) {
	for _, n := range []int{1, 64, maxQueued} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var a admission
			hot := lines("MUG")
			for range maxPerSKU {
				a.reserve(hot)
			}
			enqueue := func() { a.queue.PushBack(&ticket{items: hot, ready: make(chan struct{})}) }
			for range n {
				enqueue()
			}
			b.ReportAllocs()
			for b.Loop() {
				a.leave(hot)
				enqueue()
			}
			if a.queue.Len() != n || a.active != maxPerSKU || a.bySKU["MUG"] != maxPerSKU {
				b.Fatal("放行数不正确")
			}
		})
	}
}
