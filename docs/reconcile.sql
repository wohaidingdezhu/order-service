-- 每个订单按 SKU 比较预扣数量和库存流水。退货中还没有实际收到实物。
WITH expected AS (
    SELECT c.id, line->>'sku' AS sku,
           CASE WHEN c.status IN ('expired','cancelled','refunded') THEN 0
                ELSE -(line->>'quantity')::integer END AS delta
    FROM checkouts c CROSS JOIN LATERAL jsonb_array_elements(c.items) AS line
), actual AS (
    SELECT checkout_id AS id, sku, sum(change) AS delta
    FROM inventory_log GROUP BY checkout_id, sku
)
SELECT id, sku, e.delta AS expected_delta, a.delta AS actual_delta
FROM expected e FULL JOIN actual a USING (id,sku)
WHERE e.delta IS DISTINCT FROM a.delta;
