import React from 'react';
import { createRoot } from 'react-dom/client';
import './style.css';

function App() {
  return (
    <main className="page">
      <section className="card">
        <p className="eyebrow">Пет-проект</p>
        <h1>Книжный магазин</h1>
        <p className="description">
          Сервер запущен.. ToDo...
        </p>
        <span className="status"><i /> Интерфейс работает</span>
      </section>
    </main>
  );
}

createRoot(document.getElementById('root')).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
