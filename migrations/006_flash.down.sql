BEGIN;
DROP TABLE flash_claims;
DELETE FROM order_schema_versions WHERE version=6;
COMMIT;
