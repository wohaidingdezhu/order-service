BEGIN;
DROP TABLE order_outbox, inventory_log, checkouts;
DELETE FROM order_schema_versions WHERE version=2;
COMMIT;
