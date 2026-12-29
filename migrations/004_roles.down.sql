BEGIN;
DROP INDEX checkouts_tasks;
ALTER TABLE order_outbox DROP COLUMN actor_role;
DELETE FROM order_schema_versions WHERE version=4;
COMMIT;
