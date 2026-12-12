INSERT INTO books (title, author, price, is_active, image_key)
SELECT 'Книга для проверки каталога 1', 'Тестовый автор 1', 499.00, TRUE, 'seed-cover-01.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 1' AND author = 'Тестовый автор 1'
);

INSERT INTO books (title, author, price, is_active, image_key)
SELECT 'Книга для проверки каталога 2', 'Тестовый автор 2', 749.50, TRUE, 'seed-cover-02.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 2' AND author = 'Тестовый автор 2'
);

INSERT INTO books (title, author, price, is_active, image_key)
SELECT 'Книга для проверки каталога 3', 'Тестовый автор 3', 325.00, TRUE, 'seed-cover-03.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Книга для проверки каталога 3' AND author = 'Тестовый автор 3'
);

INSERT INTO books (title, author, price, is_active, image_key)
SELECT 'Неактивная тестовая книга', 'Тестовый автор 4', 100.00, FALSE, 'seed-cover-04.svg'
WHERE NOT EXISTS (
    SELECT 1 FROM books
    WHERE title = 'Неактивная тестовая книга' AND author = 'Тестовый автор 4'
);
