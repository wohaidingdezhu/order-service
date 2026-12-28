-- 待投递事件用租约领取。进程在发送中崩溃后，其他实例仍能重新领取。
ALTER TABLE order_outbox
    ADD COLUMN message_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
    ADD COLUMN attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN retry_at timestamptz NOT NULL DEFAULT now();

CREATE INDEX outbox_ready ON order_outbox(retry_at, event_id) WHERE sent_at IS NULL;
CREATE INDEX outbox_history ON order_outbox(checkout_id, event_id);

-- 一行既是站内通知的消费记录，也是积分流水。主键保证同一事件只入账一次。
CREATE TABLE order_receipts (
    event_id bigint PRIMARY KEY REFERENCES order_outbox(event_id),
    points bigint NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
