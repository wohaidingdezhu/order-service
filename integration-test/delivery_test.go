package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"order-service/internal/delivery"
	"order-service/internal/entity"
)

func complete(t *testing.T, l lab) int64 {
	t.Helper()
	var order entity.Checkout
	if err := json.Unmarshal(expect(t, l.checkout("a", "", "k", basket), 201), &order); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"pay", "ship", "receive"} {
		expect(t, l.checkout(operator(action), fmt.Sprintf("/%d/%s", order.ID, action), "", ""), 200)
	}
	return order.ID
}

func take(t *testing.T, ch *amqp.Channel, q string) amqp.Delivery {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		d, ok, err := ch.Get(q, false)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return d
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("队列 %s 未收到预期消息", q)
	return amqp.Delivery{}
}

func TestRabbitDelivery(t *testing.T) {
	url := os.Getenv("TEST_AMQP_URL")
	if url == "" {
		t.Skip("运行 make mq-test 使用独立 RabbitMQ 队列")
	}
	l := setup(t)
	id := complete(t, l)
	ctx := t.Context()
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal("无法连接测试 RabbitMQ")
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
	q := "shiwu.test." + rand.Text()
	if err := delivery.Declare(out, q); err != nil {
		t.Fatal(err)
	}
	defer out.QueueDelete(q+".dead", false, false, false)
	defer out.QueueDelete(q, false, false, false)
	publish, err := delivery.Publisher(out, q)
	if err != nil {
		t.Fatal(err)
	}
	consume := func(d amqp.Delivery) {
		t.Helper()
		if err := delivery.Handle(ctx, l.db, d); err != nil {
			t.Fatal(err)
		}
	}
	relay := func() {
		t.Helper()
		ok, err := delivery.RelayOne(ctx, l.db, publish)
		if !ok || err != nil {
			t.Fatalf("relay=%v err=%v", ok, err)
		}
	}
	check := func(receipts, points int) {
		t.Helper()
		var n, p int
		err := l.db.QueryRow(ctx, "SELECT count(*),coalesce(sum(points),0) FROM order_receipts").Scan(&n, &p)
		if err != nil || n != receipts || p != points {
			t.Fatalf("receipts=%d points=%d err=%v", n, p, err)
		}
	}
	in := channel()
	for range 3 {
		relay()
		consume(take(t, in, q))
	}
	check(3, 0)

	// 第四个事件为确认收货。模拟代理已收到，但转发进程在写回 sent_at 前退出。
	crash := errors.New("模拟发送端退出")
	_, err = delivery.RelayOne(ctx, l.db, func(ctx context.Context, key string) error {
		if err := publish(ctx, key); err != nil {
			return err
		}
		return crash
	})
	if !errors.Is(err, crash) {
		t.Fatal(err)
	}
	if found, err := delivery.RelayOne(ctx, l.db, publish); found || err != nil {
		t.Fatal("租约期间不应重复领取")
	}

	// 消费端已入账但未 ACK 时关闭通道，要求代理真正重投。
	first := take(t, in, q)
	if err := delivery.Receive(ctx, l.db, string(first.Body)); err != nil {
		t.Fatal(err)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	in = channel()
	second := take(t, in, q)
	if !second.Redelivered || first.MessageId != second.MessageId {
		t.Fatal("未收到同一条重新投递的消息")
	}
	consume(second)
	check(4, 108)
	if _, err = l.db.Exec(ctx, "UPDATE order_outbox SET retry_at=now() WHERE sent_at IS NULL"); err != nil {
		t.Fatal(err)
	}
	relay()
	third := take(t, in, q)
	if first.MessageId != third.MessageId {
		t.Fatal("重试更换了消息编号")
	}
	consume(third)
	check(4, 108)
	for _, action := range []string{"return", "refund"} {
		expect(t, l.checkout(operator(action), fmt.Sprintf("/%d/%s", id, action), "", ""), 200)
		relay()
		consume(take(t, in, q))
	}
	check(6, 0)
	if err := publish(ctx, "broken"); err != nil {
		t.Fatal(err)
	}
	consume(take(t, in, q))
	dead := take(t, in, q+".dead")
	if string(dead.Body) != "broken" {
		t.Fatal("死信不匹配")
	}
	if err := dead.Ack(false); err != nil {
		t.Fatal(err)
	}
	check(6, 0)
	missing, err := delivery.Publisher(channel(), q+".missing")
	if err != nil {
		t.Fatal(err)
	}
	if err = missing(ctx, "unroutable"); err == nil {
		t.Fatal("未路由消息不能视为发送成功")
	}
	t.Log("确认收货同一事件处理 3 次，只发 108 分。退款后净积分 0，坏消息进入死信队列。")
}
