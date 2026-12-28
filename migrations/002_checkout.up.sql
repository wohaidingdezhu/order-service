-- 与第一课的单商品订单分表，保留原 API 和历史数据。两种订单共用 products。
CREATE TABLE checkouts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id text NOT NULL,
    request_key varchar(64) NOT NULL,
    items jsonb NOT NULL,
    coupon text NOT NULL,
    total_cents bigint NOT NULL CHECK (total_cents > 0),
    status text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','paid','shipped','completed','cancelled','expired','returning','refunded')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp()+interval '15 minutes',
    UNIQUE(owner_id,request_key)
);
CREATE INDEX checkouts_owner ON checkouts(owner_id,id DESC);
CREATE INDEX checkouts_due ON checkouts(expires_at) WHERE status='pending';
CREATE TABLE inventory_log (
    checkout_id bigint REFERENCES checkouts(id),
    sku varchar(32) REFERENCES products(sku),
    change integer NOT NULL CHECK(change <> 0),
    reason text NOT NULL,
    PRIMARY KEY(checkout_id,sku,reason)
);
-- 每次状态变更写入同一个本地事务。事件可由后续的消息转发器领取。
CREATE TABLE order_outbox (
    event_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    checkout_id bigint REFERENCES checkouts(id),
    status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at timestamptz,
    UNIQUE(checkout_id,status)
);
