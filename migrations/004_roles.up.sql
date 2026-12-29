-- 保留历史记录的空角色，避免给旧订单补造操作人。
ALTER TABLE order_outbox ADD COLUMN actor_role text
    CHECK (actor_role IN ('buyer', 'merchant', 'support', 'scheduler'));
-- 工作台只查待发货和待退款两类订单，按编号优先处理早期订单。
CREATE INDEX checkouts_tasks ON checkouts(status,id) WHERE status IN ('paid','returning');
