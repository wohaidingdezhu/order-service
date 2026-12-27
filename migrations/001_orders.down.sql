-- 手工回退仅用于一次性测试库。删除订单和商品之前先确认备份。
BEGIN;
DROP TABLE orders;
DROP TABLE products;
DELETE FROM order_schema_versions WHERE version = 1;
COMMIT;
