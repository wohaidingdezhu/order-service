-- 在一个事务内生成临时订单，不读取、不修改业务数据。只在开发库运行。
BEGIN;
CREATE TEMP TABLE pending_lab (
    id bigint PRIMARY KEY, owner_id text NOT NULL,
    status text NOT NULL, expires_at timestamptz NOT NULL, total_cents bigint NOT NULL
);
INSERT INTO pending_lab
SELECT n, CASE WHEN n%2=0 THEN 'alice' ELSE 'bob' END,
       CASE WHEN n%500 IN (0,1) THEN 'pending' ELSE 'completed' END,
       now()+interval '15 minutes', 10880
FROM generate_series(1,100000) AS rows(n);
CREATE INDEX lab_owner ON pending_lab(owner_id,id DESC);
CREATE INDEX lab_due ON pending_lab(expires_at) WHERE status='pending';
ANALYZE pending_lab;
-- 同一个统计语句执行两遍。先看现有索引，再看专用于当前账号待付款的索引。
PREPARE pending_for(text) AS
SELECT count(*),coalesce(sum(total_cents),0)::bigint FROM pending_lab
WHERE owner_id=$1 AND status='pending' AND expires_at>now();
EXECUTE pending_for('alice');
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) EXECUTE pending_for('alice');
CREATE INDEX lab_pending ON pending_lab(owner_id,expires_at) INCLUDE (total_cents) WHERE status='pending';
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) EXECUTE pending_for('alice');
-- 改变账号分布。保留订单总数，让 1000 个账号都有 10 笔未过期待付款。
-- 以下只操作由本脚本创建的临时表和临时索引。
DROP INDEX pg_temp.lab_pending;
UPDATE pg_temp.pending_lab SET owner_id='user-'||(id%1000)::text,
    status=CASE WHEN id<=10000 THEN 'pending' ELSE 'completed' END;
ANALYZE pg_temp.pending_lab;
EXECUTE pending_for('user-7');
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) EXECUTE pending_for('user-7');
CREATE INDEX lab_pending ON pg_temp.pending_lab(owner_id,expires_at) INCLUDE (total_cents) WHERE status='pending';
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) EXECUTE pending_for('user-7');
DEALLOCATE pending_for;
ROLLBACK;
