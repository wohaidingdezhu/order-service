-- 申请行同时充当任务、幂等记录与待投递消息。服务退出后可以继续领取。
CREATE TABLE flash_claims (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    round text NOT NULL,
    owner_id text NOT NULL,
    phase text NOT NULL DEFAULT 'queued' CHECK (phase IN ('queued','ordered','sold_out','expired')),
    checkout_id bigint UNIQUE REFERENCES checkouts(id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts integer NOT NULL DEFAULT 0,
    retry_at timestamptz NOT NULL DEFAULT now(),
    settled_at timestamptz,
    UNIQUE (round, owner_id),
    CHECK ((phase='ordered') = (checkout_id IS NOT NULL)),
    CHECK (phase <> 'queued' OR settled_at IS NULL)
);
CREATE INDEX flash_due ON flash_claims(retry_at,id) WHERE settled_at IS NULL;
CREATE INDEX flash_seats ON flash_claims(round) WHERE phase IN ('queued','ordered');
