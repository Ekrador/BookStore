INSERT INTO books (title, author, price_kopecks, is_active, image_key)
SELECT 'Книга для проверки каталога 1', 'Тестовый автор 1', 49900, TRUE, 'seed-cover-01.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 1' AND author = 'Тестовый автор 1'
);

INSERT INTO inventory (book_id, quantity)
SELECT id, 5 FROM books
WHERE title = 'Книга для проверки каталога 1' AND author = 'Тестовый автор 1'
ON CONFLICT (book_id) DO NOTHING;

INSERT INTO books (title, author, price_kopecks, is_active, image_key)
SELECT 'Книга для проверки каталога 2', 'Тестовый автор 2', 74950, TRUE, 'seed-cover-02.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 2' AND author = 'Тестовый автор 2'
);

INSERT INTO inventory (book_id, quantity)
SELECT id, 5 FROM books
WHERE title = 'Книга для проверки каталога 2' AND author = 'Тестовый автор 2'
ON CONFLICT (book_id) DO NOTHING;

INSERT INTO books (title, author, price_kopecks, is_active, image_key)
SELECT 'Книга для проверки каталога 3', 'Тестовый автор 3', 32500, TRUE, 'seed-cover-03.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 3' AND author = 'Тестовый автор 3'
);

INSERT INTO inventory (book_id, quantity)
SELECT id, 5 FROM books
WHERE title = 'Книга для проверки каталога 3' AND author = 'Тестовый автор 3'
ON CONFLICT (book_id) DO NOTHING;

INSERT INTO books (title, author, price_kopecks, is_active, image_key)
SELECT 'Неактивная тестовая книга', 'Тестовый автор 4', 10000, FALSE, 'seed-cover-04.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Неактивная тестовая книга' AND author = 'Тестовый автор 4'
);

INSERT INTO inventory (book_id, quantity)
SELECT id, 2 FROM books
WHERE title = 'Неактивная тестовая книга' AND author = 'Тестовый автор 4'
ON CONFLICT (book_id) DO NOTHING;
