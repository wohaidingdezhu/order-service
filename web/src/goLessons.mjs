// 每节课的三帧分别说明初始状态、关键操作和结果，代码和正确输出由构建脚本读取。
export const lessons = [
  {
    id: "value",
    title: "值与指针",
    heading: "库存减了，快照会变吗？",
    concept: "赋值会复制值。指针保存地址，& 取地址，* 访问这个地址指向的内容。",
    steps: [
      ["原始库存", "stock 占用一处存储空间，当前值为 3。"],
      ["复制与引用", "snapshot 得到另一个整数 3，p 指向 stock。"],
      ["扣减库存", "通过 *p 扣减原值。独立的数字快照仍是下单时的值。"],
    ],
    wrong: "2 2",
    pitfall: "把商品指针当作永久快照，后续改价就可能改变历史展示。",
    use: "建单把单价写入 Snapshot，再把整单保存进 PostgreSQL。",
    path: "internal/repo/persistent/checkout/checkout.go",
  },
  {
    id: "slice",
    title: "切片与拷贝",
    heading: "为什么下单会改变购物车顺序？",
    concept:
      "切片描述底层数组的一段范围。传参会复制指向数组的指针、长度和容量，原有元素仍然共享。",
    steps: [
      ["买家选购", "购物车按 MUG、BOOK 排列，多个重试者可能共享它。"],
      ["复制元素", "Clone 分配独立的数组，把两个商品复制进去。"],
      ["排序加锁", "副本按 BOOK、MUG 排序，原购物车仍从 MUG 开始。"],
    ],
    wrong: "BOOK BOOK",
    pitfall:
      "直接排序共享切片可能引发数据竞争。Clone 只浅拷贝，嵌套切片还要单独处理。",
    use: "Place 先复制明细再按 SKU 排序。运行 TestSharedBasket 可验证八个并发重试保留原顺序。",
    path: "internal/usecase/checkout/checkout.go",
  },
  {
    id: "interface",
    title: "接口与 nil",
    heading: "为什么指针为空，接口却不为空？",
    concept:
      "接口通过方法集描述能力。any 是空接口，能接收任意类型。判断接口是否为 nil 时，还要看它有没有动态类型。",
    steps: [
      ["空指针", "p 有静态类型 *int，值是 nil。"],
      ["装入接口", "repo 保存动态类型 *int 以及这个空指针。"],
      ["判断相等", "接口里还有类型信息。只有类型和值都为空，接口才等于 nil。"],
    ],
    wrong: "true true",
    pitfall:
      "把带类型的空指针交给可选接口后，非空判断会通过，调用方法可能触发 panic。",
    use: "启动层用 var guard monitor.Breaker 表示关闭。只有启用秒杀并创建实例后才赋值。",
    path: "internal/app/app.go",
  },
  {
    id: "map",
    title: "Map 与零值",
    heading: "如何区分没有名额和没有记录？",
    concept:
      "map 通过键查找值。双返回值中的布尔值说明键是否存在，可区分缺失与显式写入的零。",
    steps: [
      ["只读查询", "未初始化的 map 读取 MUG，得到 int 零值和 false。"],
      ["初始化", "make 创建可写的 map，当前没有商品。"],
      ["占用名额", "对缺失键执行加一，先读出零，再写入 1。"],
    ],
    wrong: "0 true 1",
    pitfall: "直接写 nil map 会 panic。并发读写同一张普通 map 还需要同步。",
    use: "reserve 在同一把锁里检查所有商品，通过后才初始化计数并统一占位。",
    path: "internal/usecase/checkout/admission.go",
  },
  {
    id: "defer",
    title: "defer 与闭包",
    heading: "函数退出时，谁先释放资源？",
    concept:
      "defer 在注册时计算参数，等当前函数退出时再调用。多个 defer 按后注册先执行的顺序运行。",
    steps: [
      ["保存参数", "第一条 defer 立即保存整数 1 作为调用参数。"],
      ["捕获变量", "第二条注册闭包，执行时读取 n。随后 n 被改成 2。"],
      ["逆序执行", "闭包先输出 2 和空格，再由第一条 defer 输出已保存的 1。"],
    ],
    wrong: "1 2",
    pitfall:
      "在长循环中反复 defer 会把资源留到整个函数退出。可把单次工作提取到独立函数。",
    use: "服务退出先停消费者，再释放 Redis 和 PostgreSQL。每次成功获取准入名额后也立即登记归还。",
    path: "internal/app/app.go",
  },
  {
    id: "errors",
    title: "错误链",
    heading: "加了上下文，怎样识别原来的错误？",
    concept:
      "error 是接口。fmt.Errorf 使用 %w 保留原因，errors.Is 检查错误链，errors.As 可提取特定类型。",
    steps: [
      ["原始原因", "cause 是库存不足的错误值。"],
      ["附加上下文", "包装得到新的错误，保留一条指向原始原因的链。"],
      ["识别原因", "直接比较是不同的错误值。Is 能沿链找到 cause。"],
    ],
    wrong: "true true",
    pitfall:
      "用 %v 格式化后再比较错误字符串，会丢失原因链，错误文案变化也会破坏逻辑。",
    use: "请求合并器用 errors.Is 识别取消与超时，让尚有预算的等待者重新竞争执行权。",
    path: "internal/usecase/inflight/group.go",
  },
  {
    id: "context",
    title: "Context 与 select",
    heading: "排队时买家离开，名额怎么办？",
    concept:
      "Context 沿调用链传递取消信号和截止时间。select 等待多个通道，协程需要主动处理取消。",
    steps: [
      ["等待放行", "ready 没有发送者，也尚未关闭。"],
      ["请求取消", "调用 cancel 后，Done 通道关闭，等待者可以继续执行。"],
      [
        "检查原因",
        "此例只有取消分支就绪，Err 返回取消原因。真实排队还需检查是否已获名额。",
      ],
    ],
    wrong: "已放行",
    pitfall:
      "多个分支同时就绪时，select 不保证优先取消。只看选中的分支会漏掉名额归还。",
    use: "enter 再次检查 ctx.Err，在锁内判断应该摘掉排队记录还是退还已分配的名额。",
    path: "internal/usecase/checkout/admission.go",
  },
  {
    id: "channel",
    title: "协程与 Channel",
    heading: "一笔建单如何唤醒多个等待者？",
    concept:
      "go 启动独立执行的 goroutine。无缓冲的空结构体通道可以只传信号，关闭后所有等待者都能继续执行。",
    steps: [
      ["启动执行者", "新协程开始工作，调用者在通道上等待。"],
      [
        "先写后关",
        "执行者先写入 42，再关闭 done，结果对观察到关闭的接收者可见。",
      ],
      ["读取结果", "通道已关闭且没有剩余值，接收的第二个结果是 false。"],
    ],
    wrong: "42 true",
    pitfall:
      "先关闭再写结果会产生数据竞争。多个等待者都尝试关闭同一通道会 panic。",
    use: "Group.Do 按键合并正在处理的请求。执行者退出时删除记录、关闭 done，唤醒同一批等待者。",
    path: "internal/usecase/inflight/group.go",
  },
  {
    id: "mutex",
    title: "Mutex 与 WaitGroup",
    heading: "八个买家如何争最后一件？",
    concept:
      "Mutex 让共享操作互斥。WaitGroup 负责等待一组工作结束。这里使用 Go 1.25 起提供的 WaitGroup.Go。",
    steps: [
      ["并发启动", "八个协程共享一个库存整数。执行顺序由运行时决定。"],
      [
        "进入临界区",
        "锁把检查与扣减包在一起。只有第一位拿到锁的买家看到库存为 1。",
      ],
      [
        "等待完成",
        "每个协程退出前解锁。Wait 等所有任务结束，主协程再读取库存。",
      ],
    ],
    wrong: "-7",
    pitfall:
      "WaitGroup 不保护共享写入。进程内互斥锁也无法协调另一台机器的请求。",
    use: "准入队列用锁保护当前实例的计数。库存最终由 PostgreSQL 事务、行锁和条件更新保护。",
    path: "internal/usecase/checkout/admission.go",
  },
  {
    id: "atomic",
    title: "原子操作",
    heading: "多个请求加一，怎样避免丢失更新？",
    concept:
      "原子操作可以把单个变量的读改写作为不可分割的操作完成。多个相关变量需要共同保持约束时通常使用锁。",
    steps: [
      ["初始值", "atomic.Int64 的零值可以直接使用。"],
      [
        "并发累加",
        "每次 Add 都不可分割地更新一次计数。八次操作的先后可以不同。",
      ],
      ["汇总", "Wait 保证所有加法完成，再通过 Load 读取结果。"],
    ],
    wrong: "1",
    pitfall:
      "先 Load 再 Store 仍有空隙。要按旧值决定是否更新，可用 CompareAndSwap。",
    use: "Agent 规划器用原子布尔值抢占单个模型名额。并发失败时进入规则回退，任务版本再由数据库检查。",
    path: "internal/usecase/agent/service.go",
  },
  {
    id: "scheduler",
    title: "GMP 调度",
    heading: "12 个执行者就占 12 个 CPU 吗？",
    concept:
      "G 是待执行的协程，M 是操作系统线程，P 是执行普通 Go 代码所需的调度资源。GOMAXPROCS 限制同时执行 Go 代码的并行度。",
    steps: [
      [
        "读取 P 数",
        "传 0 只读取当前上限。即使只有一个 P，也可以运行多个协程。",
      ],
      ["创建 G", "go 让发送者进入可调度状态。M 持有 P 才能执行它的 Go 代码。"],
      [
        "通道交接",
        "接收方等待时可以挂起，让其他 G 运行。无论谁先执行，两方最终交接数字 7。",
      ],
    ],
    wrong: "false 7",
    pitfall:
      "把 goroutine 总数当作 CPU 使用率。等待数据库的协程和已就绪但等不到调度的协程处于不同状态。",
    use: "对照压测的 12 个执行者和 Grafana 调度等待 P95。已就绪等待变长时再结合 CPU 样本分析。",
    path: "integration-test/soak_test.go",
  },
  {
    id: "memory",
    title: "GC 与逃逸",
    heading: "只保留两个字节，为什么大数组还在？",
    concept:
      "垃圾回收器 GC 回收不可达的堆对象。逃逸分析由编译器判断值是否需要超出当前栈帧存活。两者发生在不同阶段。",
    steps: [
      ["分配数组", "big 可容纳 4096 字节。分配位置由编译器结合用法决定。"],
      [
        "截取窗口",
        "view 长度为 2，容量仍为 4096。只要它仍被使用，原数组就必须可访问。",
      ],
      [
        "分离数据",
        "Clone 复制两个字节。修改原数组不影响副本，其他引用消失后原数组才具备回收条件。",
      ],
    ],
    wrong: "2 2 1",
    pitfall:
      "限制切片容量仍可能引用大数组。返回指针也并非必然产生堆分配，内联和使用方式都会影响结果。",
    use: "运行 make go-bench 对照两条分配路径，再看压测的堆快照与 GC 次数。一次堆增长不足以证明泄漏。",
    path: "internal/golab/core_test.go",
  },
];
