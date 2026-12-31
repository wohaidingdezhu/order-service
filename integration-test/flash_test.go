package integration_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	v1 "order-service/internal/controller/restapi/v1"
	"order-service/internal/delivery"
	"order-service/internal/entity"
	flashredis "order-service/internal/infrastructure/flash"
	shopdb "order-service/internal/repo/persistent/checkout"
	persistent "order-service/internal/repo/persistent/order"
	"order-service/internal/usecase/checkout"
	"order-service/internal/usecase/flash"
	"order-service/internal/usecase/order"
)

func flashLab(t *testing.T) (lab, *flash.Service, *flashredis.Seats) {
	t.Helper()
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("make flash-test")
	}
	l := setup(t)
	seats := flashredis.New(addr, os.Getenv("REDIS_PASSWORD"), "flash-test:"+rand.Text())
	t.Cleanup(func() {
		defer seats.Client.Close()
		ctx, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		seats.Client.Del(ctx, seats.Prefix+":{"+flash.Round(time.Now())+"}")
	})
	store := shopdb.Store{DB: l.db}
	svc := &flash.Service{Store: store, Seats: seats}
	l.router = v1.New(order.New(persistent.New(l.db)), l.db.Ping, accounts, &checkout.Service{Repository: store, Flash: svc}, nil, nil)
	l.login(t)
	return l, svc, seats
}
func (l lab) flash(user, body string) *httptest.ResponseRecorder {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, "/v2/flash", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+l.access[user])
	w := httptest.NewRecorder()
	l.router.ServeHTTP(w, r)
	return w
}

func TestFlashCapacity(t *testing.T) {
	l, s, seats := flashLab(t)
	ctx := t.Context()
	round := flash.Round(time.Now())
	other := flashredis.New(os.Getenv("TEST_REDIS_ADDR"), os.Getenv("REDIS_PASSWORD"), seats.Prefix)
	defer other.Client.Close()
	services := []*flash.Service{s, {Store: s.Store, Seats: other}}
	// 两个独立 Redis 客户端模拟 API 多实例，128 个不同买家争 5 个名额。
	type result struct {
		claim entity.FlashClaim
		err   error
	}
	results := make(chan result, 128)
	start := make(chan struct{})
	for i := range 128 {
		go func() {
			<-start
			c, err := services[i%2].Join(ctx, entity.Actor{ID: fmt.Sprintf("buyer-%d", i), Role: entity.Buyer}, round)
			results <- result{c, err}
		}()
	}
	close(start)
	var claims []entity.FlashClaim
	for range 128 {
		r := <-results
		if errors.Is(r.err, entity.ErrFlashFull) {
			continue
		}
		if r.err != nil {
			t.Fatal(r.err)
		}
		claims = append(claims, r.claim)
	}
	key := seats.Prefix + ":{" + round + "}"
	if len(claims) != 5 || seats.Client.ZCard(ctx, key).Val() != 5 {
		t.Fatalf("预占名额异常 %d", len(claims))
	}
	// 只清除本测试的预占集合，模拟 Redis 重启。不能凭空多出第六个名额。
	if err := seats.Client.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(ctx, entity.Actor{ID: "late", Role: entity.Buyer}, round); !errors.Is(err, entity.ErrFlashFull) {
		t.Fatal("数据库配额失效", err)
	}
	for _, c := range claims {
		if err := s.Consume(ctx, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	l.reconcile(t, 10, 0, 5, 5)
	t.Log("128 个买家，5 笔订单，123 次满额，Redis 丢失后第六笔被拒绝")
}

func TestFlashHTTPAndRecovery(t *testing.T) {
	url := os.Getenv("TEST_AMQP_URL")
	if url == "" {
		t.Skip("make flash-test")
	}
	l, s, seats := flashLab(t)
	ctx := t.Context()
	round := flash.Round(time.Now())
	body := `{"round":"` + round + `"}`
	expect(t, l.flash("m", body), 403)
	expect(t, l.flash("a", `{"round":"old"}`), 409)
	expect(t, l.flash("a", `{"owner":"bob"}`), 400)
	for _, w := range burst(3, func(int) *httptest.ResponseRecorder { return l.flash("a", body) }) {
		expect(t, w, 202)
	}
	if !strings.Contains(string(expect(t, l.flash("b", ""), 200)), "ready") {
		t.Fatal("申请串号")
	}
	l.reconcile(t, 10, 5, 0, 0)
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("无法连接测试队列")
	}
	defer conn.Close()
	channel := func() *amqp.Channel {
		ch, err := conn.Channel()
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	out := channel()
	name := "shiwu.test.flash." + rand.Text()
	if err = delivery.Declare(out, name); err != nil {
		t.Fatal(err)
	}
	defer out.QueueDelete(name+".dead", false, false, false)
	defer out.QueueDelete(name, false, false, false)
	pub, err := delivery.Publisher(out, name)
	if err != nil {
		t.Fatal(err)
	}
	pipe := delivery.FlashPipeline(s, name)
	lost := errors.New("发布确认丢失")
	if _, err = pipe.Relay(ctx, func(ctx context.Context, k string) error {
		if e := pub(ctx, k); e != nil {
			return e
		}
		return lost
	}); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	if found, err := pipe.Relay(ctx, pub); err != nil || found {
		t.Fatal("租约未到期就重复发送", err)
	}
	in := channel()
	msg := take(t, in, name)
	// 模拟写完订单还没同步 Redis、还没 ACK 就崩溃。真正关闭通道触发重投。
	if _, err = s.Store.FinishFlash(ctx, string(msg.Body)); err != nil {
		t.Fatal(err)
	}
	if err = in.Close(); err != nil {
		t.Fatal(err)
	}
	l.reconcile(t, 10, 4, 1, 1)
	if _, err = l.db.Exec(ctx, "UPDATE flash_claims SET retry_at=now()"); err != nil {
		t.Fatal(err)
	}
	if found, err := pipe.Relay(ctx, pub); err != nil || !found {
		t.Fatal("租约到期未恢复", err)
	}
	in = channel()
	for range 2 {
		if err = pipe.Handle(ctx, take(t, in, name)); err != nil {
			t.Fatal(err)
		}
	}
	if found, err := pipe.Relay(ctx, pub); err != nil || found {
		t.Fatal(err)
	}
	result := string(expect(t, l.flash("a", ""), 200))
	if !strings.Contains(result, `"order_id":1`) || strings.Contains(result, "alice") {
		t.Fatal(result)
	}
	if seats.Client.ZCard(ctx, seats.Prefix+":{"+round+"}").Val() != 1 {
		t.Fatal("重复确认改变名额")
	}
	l.reconcile(t, 10, 4, 1, 1)
	t.Log("发布确认丢失与未 ACK 重投后仍只有一单、一笔流水和一条事件")
}

func TestFlashCompensation(t *testing.T) {
	l, s, seats := flashLab(t)
	ctx := t.Context()
	round := flash.Round(time.Now())
	key := seats.Prefix + ":{" + round + "}"
	if _, err := l.db.Exec(ctx, "UPDATE products SET stock=0 WHERE sku='GO-MUG'"); err != nil {
		t.Fatal(err)
	}
	for i, phase := range []string{"sold_out", "expired"} {
		actor := entity.Actor{ID: fmt.Sprintf("user-%d", i), Role: entity.Buyer}
		c, err := s.Join(ctx, actor, round)
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if _, err = l.db.Exec(ctx, "UPDATE flash_claims SET created_at=now()-interval '3 minutes' WHERE id=$1", c.ID); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err = s.Consume(ctx, c.ID); err != nil {
				t.Fatal(err)
			}
		}
		r, err := s.Status(ctx, actor)
		if err != nil || r.Phase != phase || seats.Client.ZCard(ctx, key).Val() != 0 {
			t.Fatal("补偿异常", err, r)
		}
	}
	l.reconcile(t, 10, 0, 0, 0)
	// 人工预置当前时间窗的计数，避免测试在秒边界上不稳定。
	if err := seats.Client.Set(ctx, key+":rate:alice", 5, time.Second*5).Err(); err != nil {
		t.Fatal(err)
	}
	w := l.flash("a", `{"round":"`+round+`"}`)
	expect(t, w, 429)
	if w.Header().Get("Retry-After") != "1" {
		t.Fatal("缺少重试提示")
	}
	seats.Client.Close()
	expect(t, l.flash("b", `{"round":"`+round+`"}`), 503)
	expect(t, l.flash("a", ""), 200)
}

// 实跑与 make dev-flash 相同的消费循环。先写入申请，后启动消费者，验证停机期间积压的任务能自行恢复。
func TestFlashWorkerRestart(t *testing.T) {
	url := os.Getenv("TEST_AMQP_URL")
	if url == "" {
		t.Skip("make flash-test")
	}
	l, s, _ := flashLab(t)
	round := flash.Round(time.Now())
	expect(t, l.flash("a", `{"round":"`+round+`"}`), 202)
	name := "shiwu.test.worker." + rand.Text()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("连接测试 RabbitMQ 失败")
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	if err = delivery.Declare(ch, name); err != nil {
		t.Fatal(err)
	}
	defer ch.QueueDelete(name+".dead", false, false, false)
	defer ch.QueueDelete(name, false, false, false)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); delivery.FlashPipeline(s, name).Run(ctx, url) }()
	defer func() { stop(); <-done }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		var complete bool
		if err = l.db.QueryRow(ctx, "SELECT phase='ordered' AND settled_at IS NOT NULL FROM flash_claims WHERE owner_id='alice'").Scan(&complete); err != nil {
			t.Fatal(err)
		}
		if complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("消费者启动后未处理积压申请")
		}
		time.Sleep(40 * time.Millisecond)
	}
	l.reconcile(t, 10, 4, 1, 1)
	expect(t, l.checkout("a", "/1/cancel", "", ""), 200)
	expect(t, l.flash("a", `{"round":"`+round+`"}`), 200)
	l.reconcile(t, 10, 5, 2, 2)
}

// 最后一条 UPDATE 失败时必须把订单、库存、流水和事件一起回滚。提交后 Redis
// 暂时不可用时要保留已建订单，重试只补做结算。两个故障不能采用相同的补偿方式。
func TestFlashTwoFailureBoundaries(t *testing.T) {
	l, s, seats := flashLab(t)
	ctx := t.Context()
	actor := entity.Actor{ID: "alice", Role: entity.Buyer}
	c, err := s.Join(ctx, actor, flash.Round(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.db.Exec(ctx, `ALTER TABLE flash_claims ADD CONSTRAINT fail_test CHECK(phase <> 'ordered')`); err != nil {
		t.Fatal(err)
	}
	if err = s.Consume(ctx, c.ID); err == nil {
		t.Fatal("未触发写入故障")
	}
	l.reconcile(t, 10, 5, 0, 0)
	r, err := s.Status(ctx, actor)
	if err != nil || r.Phase != "queued" {
		t.Fatal("失败后未保留排队状态", err, r)
	}
	if _, err = l.db.Exec(ctx, "ALTER TABLE flash_claims DROP CONSTRAINT fail_test"); err != nil {
		t.Fatal(err)
	}
	offline := flashredis.New(os.Getenv("TEST_REDIS_ADDR"), os.Getenv("REDIS_PASSWORD"), seats.Prefix)
	offline.Client.Close()
	interrupted := flash.Service{Store: s.Store, Seats: offline}
	if err = interrupted.Consume(ctx, c.ID); err == nil {
		t.Fatal("Redis 断开时不能确认消息")
	}
	l.reconcile(t, 10, 4, 1, 1)
	var pending bool
	if err = l.db.QueryRow(ctx, "SELECT settled_at IS NULL AND phase='ordered' FROM flash_claims WHERE id=$1", c.ID).Scan(&pending); err != nil || !pending {
		t.Fatal("应继续重试 Redis 结算", err)
	}
	if err = s.Consume(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if key, err := s.Store.LeaseFlash(ctx); err != nil || key != "" {
		t.Fatal("已结算记录仍可领取", err)
	}
	l.reconcile(t, 10, 4, 1, 1)
}
