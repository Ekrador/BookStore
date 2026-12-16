ALTER TABLE payment_attempts
    ALTER COLUMN amount_kopecks TYPE NUMERIC(12, 2)
    USING (amount_kopecks::NUMERIC / 100)::NUMERIC(12, 2);
ALTER TABLE payment_attempts RENAME COLUMN amount_kopecks TO amount;
