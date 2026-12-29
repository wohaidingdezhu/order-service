BEGIN;
DROP TABLE agent_runs;
DELETE FROM order_schema_versions WHERE version=5;
COMMIT;
