ALTER TABLE orders RENAME COLUMN total_amount TO total_kopecks;
ALTER TABLE orders
    ALTER COLUMN total_kopecks TYPE BIGINT
    USING (total_kopecks * 100)::BIGINT;

ALTER TABLE order_items RENAME COLUMN unit_price TO unit_price_kopecks;
ALTER TABLE order_items
    ALTER COLUMN unit_price_kopecks TYPE BIGINT
    USING (unit_price_kopecks * 100)::BIGINT;

ALTER TABLE order_items RENAME COLUMN line_total TO line_total_kopecks;
ALTER TABLE order_items
    ALTER COLUMN line_total_kopecks TYPE BIGINT
    USING (line_total_kopecks * 100)::BIGINT;
