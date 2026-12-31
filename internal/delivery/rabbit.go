package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const Queue = "shiwu.order-events.v1"

// Declare 先建死信队列。消息体只传随机标识，不传账号、金额或令牌。
func Declare(ch *amqp.Channel, name string) error {
	if _, err := ch.QueueDeclare(name+".dead", true, false, false, false, nil); err != nil {
		return err
	}
	_, err := ch.QueueDeclare(name, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange": "", "x-dead-letter-routing-key": name + ".dead",
		"x-queue-type": "classic",
	})
	return err
}

// Publisher 只供一个发送循环串行使用。确认失败后必须关闭本次会话。
func Publisher(ch *amqp.Channel, name string) (Publish, error) {
	if err := ch.Confirm(false); err != nil {
		return nil, err
	}
	returned := ch.NotifyReturn(make(chan amqp.Return, 1))
	return func(ctx context.Context, key string) error {
		// mandatory=true 避免路由不到队列时仍把消息标记为已送达。
		confirmation, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", name, true, false, amqp.Publishing{
			ContentType: "text/plain", DeliveryMode: amqp.Persistent, MessageId: key, Body: []byte(key),
		})
		if err != nil {
			return err
		}
		wait, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		ack, err := confirmation.WaitContext(wait)
		if err != nil {
			return err
		}
		if !ack {
			return errors.New("RabbitMQ 拒绝接收")
		}
		select {
		case <-returned:
			return errors.New("消息未成功路由")
		default:
			return nil
		}
	}, nil
}

// Handle 成功提交才 ACK。格式错误或库中没有对应事件时送往死信队列。
// 数据库临时不可用时向上返回错误，由连接关闭触发未确认消息重新入队。
func Handle(ctx context.Context, db *pgxpool.Pool, msg amqp.Delivery) error {
	key := string(msg.Body)
	var id pgtype.UUID
	if len(key) != 36 || id.Scan(key) != nil || key != msg.MessageId {
		slog.Warn("消息格式异常，转入死信队列")
		return msg.Reject(false)
	}
	if err := Receive(ctx, db, key); err != nil {
		if errors.Is(err, ErrUnknown) {
			slog.Warn("未知消息，转入死信队列")
			return msg.Reject(false)
		}
		return err
	}
	return msg.Ack(false)
}

// Pipeline 让不同队列共享发布确认、手动应答、重连和退避逻辑。
type Pipeline struct {
	Name   string
	Relay  func(context.Context, Publish) (bool, error)
	Handle func(context.Context, amqp.Delivery) error
}

// session 采用独立的发送、消费通道。每次最多取 8 条未确认消息。
func (p Pipeline) session(ctx context.Context, url string) error {
	conn, err := amqp.DialConfig(url, amqp.Config{Heartbeat: 10 * time.Second, Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		return errors.New("无法连接 RabbitMQ，请检查服务和凭证")
	}
	defer conn.Close()
	out, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = Declare(out, p.Name); err != nil {
		return err
	}
	publish, err := Publisher(out, p.Name)
	if err != nil {
		return err
	}
	in, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = in.Qos(8, 0, false); err != nil {
		return err
	}
	messages, err := in.Consume(p.Name, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	slog.Info("订单消息处理已启动", "queue", p.Name)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case m, ok := <-messages:
			if !ok {
				return errors.New("消费通道已关闭")
			}
			work, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = p.Handle(work, m)
			cancel()
			if err != nil {
				return err
			}
		case <-timer.C:
			work, cancel := context.WithTimeout(ctx, 10*time.Second)
			found, err := p.Relay(work, publish)
			cancel()
			if err != nil {
				return err
			}
			if found {
				timer.Reset(0)
			} else {
				timer.Reset(time.Second)
			}
		}
	}
}

// Run 连接掉线时重新声明队列并恢复。连续故障使用有上限的退避，避免忙等。
func Run(ctx context.Context, db *pgxpool.Pool, url string) {
	p := Pipeline{
		Name:   Queue,
		Relay:  func(ctx context.Context, publish Publish) (bool, error) { return RelayOne(ctx, db, publish) },
		Handle: func(ctx context.Context, msg amqp.Delivery) error { return Handle(ctx, db, msg) },
	}
	p.Run(ctx, url)
}

func (p Pipeline) Run(ctx context.Context, url string) {
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := p.session(ctx, url)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		slog.Warn("稍后恢复消息处理", "delay", delay, "error", fmt.Sprint(err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, 30*time.Second)
	}
}
