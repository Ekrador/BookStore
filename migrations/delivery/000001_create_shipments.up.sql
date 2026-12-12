CREATE TABLE shipments (
    id UUID PRIMARY KEY,
    order_id UUID NOT NULL UNIQUE,
    recipient_name VARCHAR(160) NOT NULL,
    recipient_phone VARCHAR(40) NOT NULL,
    shipping_address TEXT NOT NULL,
    status VARCHAR(16) NOT NULL CHECK (status IN ('PENDING', 'SHIPPED', 'DELIVERED', 'FAILED')),
    tracking_number VARCHAR(80) UNIQUE,
    failure_reason VARCHAR(240),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    shipped_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX shipments_status_created_idx ON shipments (status, created_at DESC);
