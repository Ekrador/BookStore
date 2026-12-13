ALTER TABLE books RENAME COLUMN price TO price_kopecks;
ALTER TABLE books
    ALTER COLUMN price_kopecks TYPE BIGINT
    USING (price_kopecks * 100)::BIGINT;
