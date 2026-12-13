ALTER TABLE orders
    ALTER COLUMN total_kopecks TYPE NUMERIC(12, 2)
    USING (total_kopecks::NUMERIC / 100)::NUMERIC(12, 2);
ALTER TABLE orders RENAME COLUMN total_kopecks TO total_amount;

ALTER TABLE order_items
    ALTER COLUMN unit_price_kopecks TYPE NUMERIC(12, 2)
    USING (unit_price_kopecks::NUMERIC / 100)::NUMERIC(12, 2);
ALTER TABLE order_items RENAME COLUMN unit_price_kopecks TO unit_price;

ALTER TABLE order_items
    ALTER COLUMN line_total_kopecks TYPE NUMERIC(12, 2)
    USING (line_total_kopecks::NUMERIC / 100)::NUMERIC(12, 2);
ALTER TABLE order_items RENAME COLUMN line_total_kopecks TO line_total;
