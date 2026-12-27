-- 重新启动不覆盖已有库存。新增 SKU 后请同步 web/src/catalog.mjs 并运行 npm test。
INSERT INTO products (sku, name, price_cents, stock) VALUES
    ('GO-BOOK', 'Go 实战手册', 5900, 10),
    ('GO-MUG', '咖啡杯', 2990, 5),
    ('AUDIO', '云朵头戴式耳机', 32900, 8),
    ('CLOCK', '薄荷复古闹钟', 6900, 7),
    ('NOTE', '日程手账本', 3900, 9),
    ('LAMP', '奶油蘑菇台灯', 15900, 4),
    ('BAG', '自然帆布袋', 4900, 8),
    ('KEYS', '机械键盘', 26900, 6)
ON CONFLICT (sku) DO NOTHING;
