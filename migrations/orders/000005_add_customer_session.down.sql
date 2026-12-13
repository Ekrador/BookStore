DROP INDEX IF EXISTS orders_customer_session_created_idx;

ALTER TABLE orders
    DROP COLUMN IF EXISTS customer_session_id;
