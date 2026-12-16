ALTER TABLE payment_attempts RENAME COLUMN amount TO amount_kopecks;
ALTER TABLE payment_attempts
    ALTER COLUMN amount_kopecks TYPE BIGINT
    USING (amount_kopecks * 100)::BIGINT;
