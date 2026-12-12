CREATE TABLE orders (
    id UUID PRIMARY KEY,
    idempotency_key UUID NOT NULL UNIQUE,
    status VARCHAR(32) NOT NULL CHECK (status IN (
        'PENDING_STOCK', 'PENDING_PAYMENT', 'PAID', 'CONFIRMED',
        'SHIPPED', 'CANCELLED', 'REJECTED', 'DELIVERY_FAILED'
    )),
    customer_email VARCHAR(320) NOT NULL,
    recipient_name VARCHAR(160) NOT NULL,
    recipient_phone VARCHAR(40) NOT NULL,
    shipping_address TEXT NOT NULL,
    total_amount NUMERIC(12, 2) NOT NULL CHECK (total_amount >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX orders_status_created_idx ON orders (status, created_at DESC);
CREATE INDEX orders_customer_email_created_idx ON orders (customer_email, created_at DESC);

CREATE TABLE order_items (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    book_id BIGINT NOT NULL,
    title_snapshot VARCHAR(200) NOT NULL,
    author_snapshot VARCHAR(160) NOT NULL,
    unit_price NUMERIC(12, 2) NOT NULL CHECK (unit_price >= 0),
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    line_total NUMERIC(12, 2) NOT NULL CHECK (line_total >= 0),
    UNIQUE (order_id, book_id)
);

CREATE INDEX order_items_order_id_idx ON order_items (order_id);
