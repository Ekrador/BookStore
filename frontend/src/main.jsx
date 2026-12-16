import React, { useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

const rubles = new Intl.NumberFormat('ru-RU', {
  style: 'currency',
  currency: 'RUB',
});

function newIdempotencyKey() {
  return globalThis.crypto.randomUUID();
}

const orderStatusLabels = {
  PENDING_STOCK: 'Проверяется наличие',
  PENDING_PAYMENT: 'Ожидает оплаты',
  PAYMENT_PROCESSING: 'Оплата обрабатывается',
  PAYMENT_FAILED: 'Оплата не прошла',
  PAID: 'Оплачен, ожидает отправки',
  COMPLETED: 'Выполнен',
  CANCELLED: 'Отменён',
  REJECTED: 'Отклонён',
  DELIVERY_FAILED: 'Отказ в доставке',
};

function App() {
  const [books, setBooks] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [cart, setCart] = useState([]);
  const [cartHydrated, setCartHydrated] = useState(false);
  const [cartLoadError, setCartLoadError] = useState('');
  const [cartNotice, setCartNotice] = useState('');
  const cartSaveQueue = useRef(Promise.resolve());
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
  const [page, setPage] = useState('catalog');
  const [orders, setOrders] = useState([]);
  const [ordersLoading, setOrdersLoading] = useState(false);
  const [ordersError, setOrdersError] = useState('');
  const [ordersRevision, setOrdersRevision] = useState(0);
  const [paymentBusyOrderID, setPaymentBusyOrderID] = useState('');
  const [paymentError, setPaymentError] = useState('');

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

  useEffect(() => {
    const controller = new AbortController();

    fetch('/api/cart', { signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) {
          const result = await response.json();
          throw new Error(result.error || 'Не удалось восстановить корзину');
        }
        return response.json();
      })
      .then((savedCart) => {
        setCart(savedCart);
        setCartHydrated(true);
        setCartLoadError('');
      })
      .catch((requestError) => {
        if (requestError.name !== 'AbortError') {
          setCartLoadError(requestError.message || 'Не удалось связаться с магазином');
        }
      });

    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!cartHydrated) return undefined;

    const timeoutID = setTimeout(() => {
      persistCart(cart).catch((requestError) => {
        setCartNotice(requestError.message || 'Не удалось сохранить корзину в Redis');
      });
    }, 200);

    return () => clearTimeout(timeoutID);
  }, [cart, cartHydrated]);

  useEffect(() => {
    if (page !== 'orders') return undefined;

    const controller = new AbortController();
    setOrdersLoading(true);
    setOrdersError('');

    fetch('/api/orders', { signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) {
          const result = await response.json();
          throw new Error(result.error || 'Не удалось загрузить заказы');
        }
        return response.json();
      })
      .then(setOrders)
      .catch((requestError) => {
        if (requestError.name !== 'AbortError') {
          setOrdersError(requestError.message || 'Не удалось связаться с магазином');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setOrdersLoading(false);
      });

    return () => controller.abort();
  }, [page, ordersRevision]);

  useEffect(() => {
    if (page !== 'orders' || !orders.some((order) => order.status === 'PAYMENT_PROCESSING')) {
      return undefined;
    }
    const timerID = setInterval(() => {
      setOrdersRevision((revision) => revision + 1);
    }, 1000);
    return () => clearInterval(timerID);
  }, [page, orders]);

  function addToCart(book) {
    if (!cartHydrated) return;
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
      persistCart([]).catch((requestError) => {
        setCartNotice(requestError.message || 'Не удалось очистить сохранённую корзину');
      });
      setIdempotencyKey(newIdempotencyKey());
      setOrdersRevision((revision) => revision + 1);
      setPage('orders');
    } catch (requestError) {
      setOrderError(requestError.message || 'Не удалось связаться с магазином');
    } finally {
      setOrderBusy(false);
    }
  }

  async function payOrder(order) {
    setPaymentBusyOrderID(order.id);
    setPaymentError('');
    try {
      const response = await fetch(`/api/orders/${encodeURIComponent(order.id)}/pay`, { method: 'POST' });
      const result = await response.json();
      if (!response.ok) {
        throw new Error(result.error || 'Не удалось начать оплату');
      }
      setOrders((current) => current.map((item) => (
        item.id === order.id ? { ...item, status: result.status } : item
      )));
      setOrdersRevision((revision) => revision + 1);
    } catch (requestError) {
      setPaymentError(requestError.message || 'Не удалось связаться с магазином');
    } finally {
      setPaymentBusyOrderID('');
    }
  }

  function persistCart(items) {
    const body = JSON.stringify({
      items: items.map((item) => ({ book_id: item.id, quantity: item.quantity })),
    });
    cartSaveQueue.current = cartSaveQueue.current
      .catch(() => {})
      .then(async () => {
        const response = await fetch('/api/cart', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body,
        });
        if (!response.ok) {
          const result = await response.json();
          throw new Error(result.error || 'Не удалось сохранить корзину');
        }
      });
    return cartSaveQueue.current;
  }

  const totalKopecks = cart.reduce((sum, item) => sum + item.price_kopecks * item.quantity, 0);

  return (
    <main className="page">
      <section className="card">
        <p className="eyebrow">Пет-проект</p>
        <h1>Книжный магазин</h1>
        <p className="description">
          Каталог загружается через API Gateway. Заказы привязаны к гостевой сессии в браузере.
        </p>
        <nav className="main-nav" aria-label="Разделы магазина">
          <button type="button" className={page === 'catalog' ? 'nav-button active' : 'nav-button'} onClick={() => setPage('catalog')}>
            Каталог
          </button>
          <button type="button" className={page === 'cart' ? 'nav-button active' : 'nav-button'} onClick={() => setPage('cart')}>
            Корзина ({cartHydrated ? cart.reduce((sum, item) => sum + item.quantity, 0) : '…'})
          </button>
          <button type="button" className={page === 'orders' ? 'nav-button active' : 'nav-button'} onClick={() => setPage('orders')}>
            Заказы
          </button>
        </nav>

        {page === 'catalog' && (
          <section>
            <h2>Каталог</h2>
            {loading && <p>Загружаем книги…</p>}
            {error && <p className="error">{error}</p>}
            {!loading && !error && books.length === 0 && <p>Активных книг пока нет.</p>}
            {!loading && !error && books.length > 0 && (
              <ul className="book-list">
                {books.map((book) => (
                  <li className="book" key={book.id}>
                    {book.image_url ? (
                      <img className="book-cover" src={book.image_url} alt={`Обложка: ${book.title}`} loading="lazy" />
                    ) : (
                      <div className="book-cover-placeholder" aria-hidden="true">Нет обложки</div>
                    )}
                    <div className="book-info">
                      <strong>{book.title}</strong>
                      <span>{book.author}</span>
                      <span className={book.available_quantity > 0 ? 'stock' : 'stock stock-empty'}>
                        {book.available_quantity > 0 ? `В наличии: ${book.available_quantity} шт.` : 'Нет в наличии'}
                      </span>
                    </div>
                    <span className="price">{rubles.format(book.price_kopecks / 100)}</span>
                <button
                      type="button"
                  disabled={!cartHydrated || book.available_quantity < 1 || cart.some((item) => (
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
          </section>
        )}

        {page === 'cart' && (
          <section className="checkout cart-page">
            <h2>Корзина</h2>
            {cartLoadError ? (
              <p className="error">{cartLoadError}. Обновите страницу, чтобы повторить загрузку.</p>
            ) : !cartHydrated ? (
              <p>Восстанавливаем корзину…</p>
            ) : cart.length === 0 ? (
              <p>Корзина пуста. <button type="button" className="inline-button" onClick={() => setPage('catalog')}>Перейти в каталог</button></p>
            ) : (
              <>
                {cartNotice && <p className="stock-notice" role="status">{cartNotice}</p>}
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
              <button type="submit" disabled={orderBusy || !cartHydrated}>
                {orderBusy ? 'Проверяем наличие товаров…' : 'Оформить заказ'}
              </button>
            </form>
              </>
            )}
          </section>
        )}

        {page === 'orders' && (
          <section className="orders-page">
            <h2>Мои заказы</h2>
            {paymentError && <p className="error">{paymentError}</p>}
            {createdOrder && <p className="order-success">Заказ {createdOrder.id} создан. Статус: {orderStatusLabels[createdOrder.status] || createdOrder.status}.</p>}
            {ordersLoading && <p>Загружаем заказы…</p>}
            {ordersError && <p className="error">{ordersError}</p>}
            {!ordersLoading && !ordersError && orders.length === 0 && <p>В этой гостевой сессии пока нет заказов.</p>}
            {!ordersLoading && !ordersError && orders.map((order) => (
              <article className="order-card" key={order.id}>
                <div className="order-heading">
                  <strong>Заказ {order.id}</strong>
                  <span className="order-status">{orderStatusLabels[order.status] || order.status}</span>
                </div>
                <p className="order-date">Создан: {new Date(order.created_at).toLocaleString('ru-RU')}</p>
                <ul className="order-items">
                  {order.items.map((item) => (
                    <li key={item.book_id}>
                      <span>{item.title} — {item.quantity} шт.</span>
                      <span>{rubles.format(item.line_total_kopecks / 100)}</span>
                    </li>
                  ))}
                </ul>
                <p className="order-total">Итого: {rubles.format(order.total_kopecks / 100)}</p>
                {order.status === 'PENDING_PAYMENT' && (
                  <button
                    type="button"
                    disabled={paymentBusyOrderID === order.id}
                    onClick={() => payOrder(order)}
                  >
                    {paymentBusyOrderID === order.id ? 'Оплачиваем заказ…' : 'Оплатить'}
                  </button>
                )}
                {order.status === 'PAYMENT_PROCESSING' && (
                  <p className="payment-progress" role="status">Оплачиваем заказ…</p>
                )}
              </article>
            ))}
          </section>
        )}

        {page !== 'orders' && createdOrder && (
          <p className="order-success">
            Заказ {createdOrder.id} создан. Статус: {orderStatusLabels[createdOrder.status] || createdOrder.status}.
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
