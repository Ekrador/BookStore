import React, { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

const rubles = new Intl.NumberFormat('ru-RU', {
  style: 'currency',
  currency: 'RUB',
});

function newIdempotencyKey() {
  return globalThis.crypto.randomUUID();
}

function App() {
  const [books, setBooks] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [cart, setCart] = useState([]);
  const [cartNotice, setCartNotice] = useState('');
  const [checkout, setCheckout] = useState({
    customer_email: '',
    recipient_name: '',
    recipient_phone: '',
    shipping_address: '',
  });
  const [idempotencyKey, setIdempotencyKey] = useState(newIdempotencyKey);
  const [orderBusy, setOrderBusy] = useState(false);
  const [orderError, setOrderError] = useState('');
  const [createdOrder, setCreatedOrder] = useState(null);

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

  function addToCart(book) {
    const maxQuantity = Math.min(Number(book.available_quantity ?? 0), 100);
    const existing = cart.find((item) => item.id === book.id);
    if (maxQuantity < 1) {
      setCartNotice('Этой книги сейчас нет в наличии.');
      return;
    }
    if (existing && existing.quantity >= maxQuantity) {
      setCartNotice(`В наличии только ${maxQuantity} шт. этой книги.`);
      return;
    }

    setCart((current) => {
      if (current.some((item) => item.id === book.id)) {
        return current.map((item) => (
          item.id === book.id ? { ...item, quantity: item.quantity + 1 } : item
        ));
      }
      return [...current, { ...book, quantity: 1 }];
    });
    setCartNotice('');
    setIdempotencyKey(newIdempotencyKey());
    setCreatedOrder(null);
    setOrderError('');
  }

  function changeQuantity(bookID, quantity) {
    const parsedQuantity = Number(quantity);
    const book = books.find((item) => item.id === bookID);
    const maxQuantity = Math.min(Number(book?.available_quantity ?? 0), 100);
    if (!Number.isInteger(parsedQuantity) || parsedQuantity < 1 || parsedQuantity > maxQuantity) {
      setCartNotice(`Можно заказать не больше ${maxQuantity} шт. этой книги.`);
      return;
    }
    setCart((current) => current.map((item) => (
      item.id === bookID ? { ...item, quantity: parsedQuantity } : item
    )));
    setCartNotice('');
    setIdempotencyKey(newIdempotencyKey());
    setCreatedOrder(null);
  }

  function removeFromCart(bookID) {
    setCart((current) => current.filter((item) => item.id !== bookID));
    setIdempotencyKey(newIdempotencyKey());
    setCreatedOrder(null);
    setCartNotice('');
  }

  function changeCheckout(event) {
    const { name, value } = event.target;
    setCheckout((current) => ({ ...current, [name]: value }));
  }

  async function submitOrder(event) {
    event.preventDefault();
    setOrderBusy(true);
    setOrderError('');

    try {
      const response = await fetch('/api/orders', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': idempotencyKey,
        },
        body: JSON.stringify({
          ...checkout,
          items: cart.map((item) => ({ book_id: item.id, quantity: item.quantity })),
        }),
      });
      const result = await response.json();
      if (!response.ok) {
        if (response.status === 409 && Array.isArray(result.items)) {
          const issuesByBookID = new Map(result.items.map((issue) => [issue.book_id, issue]));
          setBooks((current) => current.map((book) => {
            const issue = issuesByBookID.get(book.id);
            return issue ? { ...book, available_quantity: issue.available_quantity } : book;
          }));

          const changes = [];
          const correctedCart = cart.flatMap((item) => {
            const issue = issuesByBookID.get(item.id);
            if (!issue) return [item];
            if (issue.available_quantity <= 0) {
              changes.push(`«${item.title}» удалена из корзины: сейчас нет в наличии.`);
              return [];
            }
            if (item.quantity > issue.available_quantity) {
              changes.push(`«${item.title}»: количество уменьшено с ${item.quantity} до ${issue.available_quantity} шт.`);
            }
            return [{ ...item, available_quantity: issue.available_quantity, quantity: Math.min(item.quantity, issue.available_quantity) }];
          });
          setCart(correctedCart);
          setCartNotice([result.error, ...changes].filter(Boolean).join(' '));
          setOrderError('');
          return;
        }
        throw new Error(result.error || 'Не удалось создать заказ');
      }

      setCreatedOrder(result);
      setCart([]);
      setIdempotencyKey(newIdempotencyKey());
    } catch (requestError) {
      setOrderError(requestError.message || 'Не удалось связаться с магазином');
    } finally {
      setOrderBusy(false);
    }
  }

  const totalKopecks = cart.reduce((sum, item) => sum + item.price_kopecks * item.quantity, 0);

  return (
    <main className="page">
      <section className="card">
        <p className="eyebrow">Пет-проект</p>
        <h1>Книжный магазин</h1>
        <p className="description">
          Каталог загружается через API Gateway. Заказ сохраняется в сервисе заказов.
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
                <div className="book-info">
                  <strong>{book.title}</strong>
                  <span>{book.author}</span>
                  <span className={book.available_quantity > 0 ? 'stock' : 'stock stock-empty'}>
                    {book.available_quantity > 0
                      ? `В наличии: ${book.available_quantity} шт.`
                      : 'Нет в наличии'}
                  </span>
                </div>
                <span className="price">{rubles.format(book.price_kopecks / 100)}</span>
                <button
                  type="button"
                  disabled={book.available_quantity < 1 || cart.some((item) => (
                    item.id === book.id && item.quantity >= Math.min(book.available_quantity, 100)
                  ))}
                  onClick={() => addToCart(book)}
                >
                  {book.available_quantity < 1
                    ? 'Нет в наличии'
                    : cart.some((item) => item.id === book.id && item.quantity >= Math.min(book.available_quantity, 100))
                      ? 'В корзине максимум'
                      : 'В корзину'}
                </button>
              </li>
            ))}
          </ul>
        )}

        {cartNotice && <p className="stock-notice" role="status">{cartNotice}</p>}

        {cart.length > 0 && (
          <section className="checkout">
            <h2>Корзина</h2>
            <ul className="cart-list">
              {cart.map((item) => (
                <li className="cart-item" key={item.id}>
                  <div className="cart-book">
                    <strong>{item.title}</strong>
                    <span>{rubles.format((item.price_kopecks * item.quantity) / 100)}</span>
                  </div>
                  <label className="quantity">
                    Количество
                    <input
                      type="number"
                      min="1"
                      max={Math.min(item.available_quantity, 100)}
                      value={item.quantity}
                      onChange={(event) => changeQuantity(item.id, event.target.value)}
                    />
                  </label>
                  <button type="button" className="secondary-button" onClick={() => removeFromCart(item.id)}>
                    Удалить
                  </button>
                </li>
              ))}
            </ul>
            <p className="order-total">Итого: {rubles.format(totalKopecks / 100)}</p>

            <h2>Данные для доставки</h2>
            <form className="checkout-form" onSubmit={submitOrder}>
              <label>
                Электронная почта
                <input
                  required
                  maxLength="320"
                  type="email"
                  name="customer_email"
                  value={checkout.customer_email}
                  onChange={changeCheckout}
                />
              </label>
              <label>
                Имя получателя
                <input
                  required
                  maxLength="160"
                  name="recipient_name"
                  value={checkout.recipient_name}
                  onChange={changeCheckout}
                />
              </label>
              <label>
                Телефон
                <input
                  required
                  maxLength="40"
                  type="tel"
                  name="recipient_phone"
                  value={checkout.recipient_phone}
                  onChange={changeCheckout}
                />
              </label>
              <label>
                Адрес доставки
                <textarea
                  required
                  maxLength="2000"
                  rows="3"
                  name="shipping_address"
                  value={checkout.shipping_address}
                  onChange={changeCheckout}
                />
              </label>
              {orderError && <p className="error">{orderError}</p>}
              <button type="submit" disabled={orderBusy}>
                {orderBusy ? 'Проверяем наличие товаров…' : 'Оформить заказ'}
              </button>
            </form>
          </section>
        )}

        {createdOrder && (
          <p className="order-success">
            Заказ {createdOrder.id} создан. Статус: {createdOrder.status}.
          </p>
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
