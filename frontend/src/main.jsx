import React, { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

function App() {
  const [books, setBooks] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  useEffect(() => {
    const controller = new AbortController();

    fetch('/api/books', { signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) {
          throw new Error('Не удалось загрузить каталог');
        }
        return response.json();
      })
      .then(setBooks)
      .catch((requestError) => {
        if (requestError.name !== 'AbortError') {
          setError(requestError.message);
        }
      })
      .finally(() => setLoading(false));

    return () => controller.abort();
  }, []);

  return (
    <main className="page">
      <section className="card">
        <p className="eyebrow">Пет-проект</p>
        <h1>Книжный магазин</h1>
        <p className="description">
          Каталог книг загружается через API Gateway.
        </p>
        <h2>Каталог</h2>
        {loading && <p>Загружаем книги…</p>}
        {error && <p className="error">{error}</p>}
        {!loading && !error && books.length === 0 && <p>Активных книг пока нет.</p>}
        {!loading && !error && books.length > 0 && (
          <ul className="book-list">
            {books.map((book) => (
              <li className="book" key={book.id}>
                {book.image_url ? (
                  <img
                    className="book-cover"
                    src={book.image_url}
                    alt={`Обложка: ${book.title}`}
                    loading="lazy"
                  />
                ) : (
                  <div className="book-cover-placeholder" aria-hidden="true">
                    Нет обложки
                  </div>
                )}
                <div>
                  <strong>{book.title}</strong>
                  <span>{book.author}</span>
                </div>
                <span className="price">{book.price} ₽</span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </main>
  );
}

createRoot(document.getElementById('root')).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
