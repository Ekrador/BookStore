CREATE TABLE inventory (
    book_id BIGINT PRIMARY KEY REFERENCES books(id) ON DELETE RESTRICT,
    quantity INTEGER NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    reserved_quantity INTEGER NOT NULL DEFAULT 0 CHECK (reserved_quantity >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT inventory_reserved_not_over_quantity
        CHECK (reserved_quantity <= quantity)
);

CREATE TABLE inventory_reservations (
    order_id UUID NOT NULL,
    book_id BIGINT NOT NULL REFERENCES books(id) ON DELETE RESTRICT,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    status VARCHAR(16) NOT NULL CHECK (status IN ('reserved', 'released', 'consumed')),
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, book_id)
);

CREATE INDEX inventory_reservations_expiry_idx
    ON inventory_reservations (expires_at)
    WHERE status = 'reserved';
