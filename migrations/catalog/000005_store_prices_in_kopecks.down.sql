ALTER TABLE books
    ALTER COLUMN price_kopecks TYPE NUMERIC(12, 2)
    USING (price_kopecks::NUMERIC / 100)::NUMERIC(12, 2);
ALTER TABLE books RENAME COLUMN price_kopecks TO price;
