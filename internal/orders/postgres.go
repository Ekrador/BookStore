package orders

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Create(ctx context.Context, id, idempotencyKey string, order Order) (Order, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Order{}, false, fmt.Errorf("begin create order transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	const insertOrder = `
		INSERT INTO orders (
			id, idempotency_key, customer_session_id, status, customer_email, recipient_name,
			recipient_phone, shipping_address, total_kopecks
		)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (idempotency_key) DO NOTHING
		RETURNING id::text, status, customer_email, recipient_name,
			recipient_phone, shipping_address, total_kopecks, created_at
	`
	err = tx.QueryRow(ctx, insertOrder,
		id,
		idempotencyKey,
		order.CustomerSessionID,
		order.Status,
		order.CustomerEmail,
		order.RecipientName,
		order.RecipientPhone,
		order.ShippingAddress,
		order.TotalKopecks,
	).Scan(
		&order.ID,
		&order.Status,
		&order.CustomerEmail,
		&order.RecipientName,
		&order.RecipientPhone,
		&order.ShippingAddress,
		&order.TotalKopecks,
		&order.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		order, err = loadByIdempotencyKey(ctx, tx, idempotencyKey, order.CustomerSessionID)
		if err != nil {
			return Order{}, false, fmt.Errorf("load existing idempotent order: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return Order{}, false, fmt.Errorf("commit existing order transaction: %w", err)
		}
		return order, false, nil
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("insert order: %w", err)
	}

	for _, item := range order.Items {
		const insertItem = `
			INSERT INTO order_items (
				order_id, book_id, title_snapshot, author_snapshot,
				unit_price_kopecks, quantity, line_total_kopecks
			)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7)
		`
		if _, err := tx.Exec(ctx, insertItem,
			order.ID,
			item.BookID,
			item.Title,
			item.Author,
			item.UnitPriceKopecks,
			item.Quantity,
			item.LineTotalKopecks,
		); err != nil {
			return Order{}, false, fmt.Errorf("insert order item for book %d: %w", item.BookID, err)
		}
	}

	const insertHistory = `
		INSERT INTO order_status_history (order_id, previous_status, new_status, reason)
		VALUES ($1::uuid, NULL, $2, $3)
	`
	if _, err := tx.Exec(ctx, insertHistory, order.ID, order.Status, "Остатки зарезервированы; заказ создан"); err != nil {
		return Order{}, false, fmt.Errorf("insert initial order status: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, false, fmt.Errorf("commit create order transaction: %w", err)
	}
	return order, true, nil
}

// ListBySession возвращает только заказы, принадлежащие гостевой cookie-сессии.
func (r *PostgresRepository) ListBySession(ctx context.Context, sessionID string) ([]Order, error) {
	const query = `
		SELECT o.id::text, o.status, o.customer_email, o.recipient_name,
			o.recipient_phone, o.shipping_address, o.total_kopecks, o.created_at,
			i.book_id, i.title_snapshot, i.author_snapshot,
			i.unit_price_kopecks, i.quantity, i.line_total_kopecks
		FROM orders o
		JOIN order_items i ON i.order_id = o.id
		WHERE o.customer_session_id = $1::uuid
		ORDER BY o.created_at DESC, o.id, i.id
	`
	rows, err := r.pool.Query(ctx, query, sessionID)
	if err != nil {
		return nil, fmt.Errorf("query orders for guest session: %w", err)
	}
	defer rows.Close()

	orders := make([]Order, 0)
	orderIndex := make(map[string]int)
	for rows.Next() {
		var order Order
		var item Item
		if err := rows.Scan(
			&order.ID, &order.Status, &order.CustomerEmail, &order.RecipientName,
			&order.RecipientPhone, &order.ShippingAddress, &order.TotalKopecks, &order.CreatedAt,
			&item.BookID, &item.Title, &item.Author, &item.UnitPriceKopecks, &item.Quantity, &item.LineTotalKopecks,
		); err != nil {
			return nil, fmt.Errorf("scan customer order: %w", err)
		}
		index, exists := orderIndex[order.ID]
		if !exists {
			order.Items = make([]Item, 0, 1)
			orders = append(orders, order)
			index = len(orders) - 1
			orderIndex[order.ID] = index
		}
		orders[index].Items = append(orders[index].Items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate customer orders: %w", err)
	}
	return orders, nil
}

// UpdateStatus меняет статус заказа и историю в одной транзакции.
func (r *PostgresRepository) UpdateStatus(ctx context.Context, orderID, newStatus, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin update order status transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	var previousStatus string
	const selectStatus = `SELECT status FROM orders WHERE id = $1::uuid FOR UPDATE`
	if err := tx.QueryRow(ctx, selectStatus, orderID).Scan(&previousStatus); err != nil {
		return fmt.Errorf("read order status before update: %w", err)
	}
	if previousStatus == newStatus {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit unchanged order status: %w", err)
		}
		return nil
	}
	if previousStatus != PendingStock || (newStatus != PendingPayment && newStatus != Rejected) {
		return fmt.Errorf("unsupported order status transition: %s -> %s", previousStatus, newStatus)
	}

	const updateOrder = `UPDATE orders SET status = $2, updated_at = now() WHERE id = $1::uuid`
	if _, err := tx.Exec(ctx, updateOrder, orderID, newStatus); err != nil {
		return fmt.Errorf("update order status: %w", err)
	}
	const insertHistory = `
		INSERT INTO order_status_history (order_id, previous_status, new_status, reason)
		VALUES ($1::uuid, $2, $3, $4)
	`
	if _, err := tx.Exec(ctx, insertHistory, orderID, previousStatus, newStatus, reason); err != nil {
		return fmt.Errorf("insert order status history: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit update order status transaction: %w", err)
	}
	return nil
}

func loadByIdempotencyKey(ctx context.Context, tx pgx.Tx, key, sessionID string) (Order, error) {
	var order Order
	const selectOrder = `
		SELECT id::text, status, customer_email, recipient_name,
			recipient_phone, shipping_address, total_kopecks, created_at
		FROM orders
		WHERE idempotency_key = $1::uuid AND customer_session_id = $2::uuid
	`
	if err := tx.QueryRow(ctx, selectOrder, key, sessionID).Scan(
		&order.ID,
		&order.Status,
		&order.CustomerEmail,
		&order.RecipientName,
		&order.RecipientPhone,
		&order.ShippingAddress,
		&order.TotalKopecks,
		&order.CreatedAt,
	); err != nil {
		return Order{}, err
	}

	const selectItems = `
		SELECT book_id, title_snapshot, author_snapshot,
			unit_price_kopecks, quantity, line_total_kopecks
		FROM order_items
		WHERE order_id = $1::uuid
		ORDER BY id
	`
	rows, err := tx.Query(ctx, selectItems, order.ID)
	if err != nil {
		return Order{}, fmt.Errorf("query existing order items: %w", err)
	}
	defer rows.Close()

	order.Items = make([]Item, 0)
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.BookID, &item.Title, &item.Author, &item.UnitPriceKopecks, &item.Quantity, &item.LineTotalKopecks); err != nil {
			return Order{}, fmt.Errorf("scan existing order item: %w", err)
		}
		order.Items = append(order.Items, item)
	}
	if err := rows.Err(); err != nil {
		return Order{}, fmt.Errorf("iterate existing order items: %w", err)
	}
	return order, nil
}
