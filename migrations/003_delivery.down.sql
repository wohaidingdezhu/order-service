BEGIN;
DROP TABLE order_receipts;
DROP INDEX outbox_ready, outbox_history;
ALTER TABLE order_outbox DROP COLUMN message_id, DROP COLUMN attempts, DROP COLUMN retry_at;
DELETE FROM order_schema_versions WHERE version=3;
COMMIT;
