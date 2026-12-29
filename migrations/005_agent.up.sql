-- 每一条工具观察都是一个检查点。审批对象绑定到同一份不可变的订单快照。
CREATE TABLE agent_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id text NOT NULL,
    checkout_id bigint NOT NULL REFERENCES checkouts(id),
    snapshot jsonb NOT NULL,
    phase text NOT NULL DEFAULT 'running'
        CHECK (phase IN ('running','review','done','rejected','stopped','stale')),
    steps jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_array_length(steps) <= 4),
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX agent_active ON agent_runs(owner_id,checkout_id)
    WHERE phase IN ('running','review');
CREATE INDEX agent_recent ON agent_runs(owner_id,updated_at DESC,id DESC);
