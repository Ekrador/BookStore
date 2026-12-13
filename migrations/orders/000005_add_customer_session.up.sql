ALTER TABLE orders ADD COLUMN customer_session_id UUID;

UPDATE orders
SET customer_session_id = gen_random_uuid()
WHERE customer_session_id IS NULL;

ALTER TABLE orders
    ALTER COLUMN customer_session_id SET NOT NULL;

CREATE INDEX orders_customer_session_created_idx
    ON orders (customer_session_id, created_at DESC);
