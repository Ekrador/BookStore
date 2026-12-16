package catalog

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrBookUnavailable       = errors.New("книга отсутствует, неактивна или не учтена на складе")
	ErrInsufficientInventory = errors.New("недостаточно свободного остатка")
	ErrReservationConflict   = errors.New("заказ уже имеет другое состояние резервирования")
	ErrReservationNotFound   = errors.New("резерв заказа не найден")
)

type ReservationItem struct {
	BookID   int64
	Quantity int32
}

type InventoryAvailabilityIssue struct {
	BookID            int64
	RequestedQuantity int32
	AvailableQuantity int32
	Reason            string
}

// Book представляет запись каталога, прочитанную из catalog_db.
type Book struct {
	ID                int64  `json:"id"`
	Title             string `json:"title"`
	Author            string `json:"author"`
	PriceKopecks      int64  `json:"price_kopecks"`
	IsActive          bool   `json:"is_active"`
	ImageKey          string `json:"image_key"`
	AvailableQuantity int32  `json:"available_quantity"`
}

// PostgresRepository читает данные каталога из PostgreSQL.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// ListActiveBooks возвращает активные книги в порядке их идентификаторов.
func (r *PostgresRepository) ListActiveBooks(ctx context.Context) ([]Book, error) {
	const query = `
		SELECT b.id, b.title, b.author, b.price_kopecks, b.is_active, b.image_key,
			COALESCE(i.quantity - i.reserved_quantity, 0)::integer
		FROM books b
		LEFT JOIN inventory i ON i.book_id = b.id
		WHERE b.is_active = TRUE
		ORDER BY b.id
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query active books: %w", err)
	}
	defer rows.Close()

	books := make([]Book, 0)
	for rows.Next() {
		var book Book
		if err := rows.Scan(&book.ID, &book.Title, &book.Author, &book.PriceKopecks, &book.IsActive, &book.ImageKey, &book.AvailableQuantity); err != nil {
			return nil, fmt.Errorf("scan book row: %w", err)
		}
		books = append(books, book)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate book rows: %w", err)
	}

	return books, nil
}

// GetActiveBooksByIDs возвращает только запрошенные активные книги.
func (r *PostgresRepository) GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]Book, error) {
	const query = `
		SELECT b.id, b.title, b.author, b.price_kopecks, b.is_active, b.image_key,
			COALESCE(i.quantity - i.reserved_quantity, 0)::integer
		FROM books b
		LEFT JOIN inventory i ON i.book_id = b.id
		WHERE b.id = ANY($1) AND b.is_active = TRUE
		ORDER BY b.id
	`

	rows, err := r.pool.Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("query active books by IDs: %w", err)
	}
	defer rows.Close()

	books := make([]Book, 0, len(ids))
	for rows.Next() {
		var book Book
		if err := rows.Scan(&book.ID, &book.Title, &book.Author, &book.PriceKopecks, &book.IsActive, &book.ImageKey, &book.AvailableQuantity); err != nil {
			return nil, fmt.Errorf("scan book row: %w", err)
		}
		books = append(books, book)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate book rows: %w", err)
	}

	return books, nil
}

// ReserveInventory атомарно резервирует все позиции заказа или не резервирует ни одной.
func (r *PostgresRepository) ReserveInventory(ctx context.Context, orderID string, items []ReservationItem) (bool, []InventoryAvailabilityIssue, error) {
	orderedItems := append([]ReservationItem(nil), items...)
	sort.Slice(orderedItems, func(i, j int) bool {
		return orderedItems[i].BookID < orderedItems[j].BookID
	})

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, nil, fmt.Errorf("begin inventory reservation transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	const lockOrder = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`
	if _, err := tx.Exec(ctx, lockOrder, orderID); err != nil {
		return false, nil, fmt.Errorf("lock reservation by order ID: %w", err)
	}

	const existingQuery = `
		SELECT book_id, quantity, status
		FROM inventory_reservations
		WHERE order_id = $1::uuid
		ORDER BY book_id
		FOR UPDATE
	`
	rows, err := tx.Query(ctx, existingQuery, orderID)
	if err != nil {
		return false, nil, fmt.Errorf("query existing inventory reservation: %w", err)
	}
	existing := make(map[int64]struct {
		quantity int32
		status   string
	}, len(orderedItems))
	for rows.Next() {
		var bookID int64
		var reservation struct {
			quantity int32
			status   string
		}
		if err := rows.Scan(&bookID, &reservation.quantity, &reservation.status); err != nil {
			rows.Close()
			return false, nil, fmt.Errorf("scan existing inventory reservation: %w", err)
		}
		existing[bookID] = reservation
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, nil, fmt.Errorf("iterate existing inventory reservations: %w", err)
	}
	rows.Close()

	if len(existing) > 0 {
		if len(existing) != len(orderedItems) {
			return false, nil, ErrReservationConflict
		}
		for _, item := range orderedItems {
			reservation, ok := existing[item.BookID]
			if !ok || reservation.quantity != item.Quantity || reservation.status != "reserved" {
				return false, nil, ErrReservationConflict
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return false, nil, fmt.Errorf("commit idempotent inventory reservation: %w", err)
		}
		return true, nil, nil
	}

	bookIDs := make([]int64, 0, len(orderedItems))
	for _, item := range orderedItems {
		bookIDs = append(bookIDs, item.BookID)
	}

	const lockInventory = `
		SELECT b.id, i.quantity, i.reserved_quantity
		FROM books b
		JOIN inventory i ON i.book_id = b.id
		WHERE b.id = ANY($1) AND b.is_active = TRUE
		ORDER BY b.id
		FOR UPDATE OF b, i
	`
	rows, err = tx.Query(ctx, lockInventory, bookIDs)
	if err != nil {
		return false, nil, fmt.Errorf("lock books and inventory for reservation: %w", err)
	}
	stockByID := make(map[int64]struct {
		quantity         int32
		reservedQuantity int32
	}, len(orderedItems))
	for rows.Next() {
		var bookID int64
		var stock struct {
			quantity         int32
			reservedQuantity int32
		}
		if err := rows.Scan(&bookID, &stock.quantity, &stock.reservedQuantity); err != nil {
			rows.Close()
			return false, nil, fmt.Errorf("scan locked inventory: %w", err)
		}
		stockByID[bookID] = stock
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, nil, fmt.Errorf("iterate locked inventory: %w", err)
	}
	rows.Close()
	issues := make([]InventoryAvailabilityIssue, 0)
	for _, item := range orderedItems {
		stock, ok := stockByID[item.BookID]
		if !ok {
			issues = append(issues, InventoryAvailabilityIssue{
				BookID: item.BookID, RequestedQuantity: item.Quantity, AvailableQuantity: 0, Reason: "unavailable",
			})
			continue
		}
		available := stock.quantity - stock.reservedQuantity
		if available < item.Quantity {
			issues = append(issues, InventoryAvailabilityIssue{
				BookID: item.BookID, RequestedQuantity: item.Quantity, AvailableQuantity: available, Reason: "insufficient",
			})
		}
	}
	if len(issues) > 0 {
		return false, issues, nil
	}

	for _, item := range orderedItems {
		const updateInventory = `
			UPDATE inventory
			SET reserved_quantity = reserved_quantity + $2, updated_at = now()
			WHERE book_id = $1
		`
		if _, err := tx.Exec(ctx, updateInventory, item.BookID, item.Quantity); err != nil {
			return false, nil, fmt.Errorf("increase reserved quantity for book %d: %w", item.BookID, err)
		}

		const insertReservation = `
			INSERT INTO inventory_reservations (order_id, book_id, quantity, status, expires_at)
			VALUES ($1::uuid, $2, $3, 'reserved', now() + interval '15 minutes')
		`
		if _, err := tx.Exec(ctx, insertReservation, orderID, item.BookID, item.Quantity); err != nil {
			return false, nil, fmt.Errorf("insert reservation for book %d: %w", item.BookID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return false, nil, fmt.Errorf("commit inventory reservation: %w", err)
	}
	return true, nil, nil
}

// ReleaseExpiredReservations освобождает остатки по истёкшим резервам одним запросом.
func (r *PostgresRepository) ReleaseExpiredReservations(ctx context.Context) error {
	const query = `
		WITH expired AS (
			UPDATE inventory_reservations
			SET status = 'released', updated_at = now()
			WHERE status = 'reserved' AND expires_at <= now()
			RETURNING book_id, quantity
		), expired_totals AS (
			SELECT book_id, SUM(quantity)::integer AS quantity
			FROM expired
			GROUP BY book_id
		)
		UPDATE inventory i
		SET reserved_quantity = i.reserved_quantity - expired_totals.quantity,
			updated_at = now()
		FROM expired_totals
		WHERE i.book_id = expired_totals.book_id
	`
	if _, err := r.pool.Exec(ctx, query); err != nil {
		return fmt.Errorf("release expired inventory reservations: %w", err)
	}
	return nil
}

// ConsumeReservation списывает со склада все ранее зарезервированные позиции заказа.
// Повторный вызов для уже списанного резерва безопасен.
func (r *PostgresRepository) ConsumeReservation(ctx context.Context, orderID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin consume inventory reservation transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	const lockOrder = `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`
	if _, err := tx.Exec(ctx, lockOrder, orderID); err != nil {
		return fmt.Errorf("lock inventory reservation for consumption: %w", err)
	}

	const selectReservations = `
		SELECT book_id, quantity, status
		FROM inventory_reservations
		WHERE order_id = $1::uuid
		ORDER BY book_id
		FOR UPDATE
	`
	rows, err := tx.Query(ctx, selectReservations, orderID)
	if err != nil {
		return fmt.Errorf("query reservation before consumption: %w", err)
	}
	type reservation struct {
		bookID   int64
		quantity int32
		status   string
	}
	reservations := make([]reservation, 0)
	for rows.Next() {
		var item reservation
		if err := rows.Scan(&item.bookID, &item.quantity, &item.status); err != nil {
			rows.Close()
			return fmt.Errorf("scan reservation before consumption: %w", err)
		}
		reservations = append(reservations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate reservations before consumption: %w", err)
	}
	rows.Close()
	if len(reservations) == 0 {
		return ErrReservationNotFound
	}

	allConsumed := true
	for _, item := range reservations {
		if item.status != "consumed" {
			allConsumed = false
		}
		if item.status != "consumed" && item.status != "reserved" {
			return ErrReservationConflict
		}
	}
	if allConsumed {
		return tx.Commit(ctx)
	}
	for _, item := range reservations {
		if item.status == "consumed" {
			return ErrReservationConflict
		}
		const updateInventory = `
			UPDATE inventory
			SET quantity = quantity - $2,
				reserved_quantity = reserved_quantity - $2,
				updated_at = now()
			WHERE book_id = $1 AND quantity >= $2 AND reserved_quantity >= $2
		`
		result, err := tx.Exec(ctx, updateInventory, item.bookID, item.quantity)
		if err != nil {
			return fmt.Errorf("deduct inventory for book %d: %w", item.bookID, err)
		}
		if result.RowsAffected() != 1 {
			return fmt.Errorf("inventory invariant failed while consuming reservation for book %d", item.bookID)
		}
		const markConsumed = `
			UPDATE inventory_reservations
			SET status = 'consumed', updated_at = now()
			WHERE order_id = $1::uuid AND book_id = $2 AND status = 'reserved'
		`
		if _, err := tx.Exec(ctx, markConsumed, orderID, item.bookID); err != nil {
			return fmt.Errorf("mark reservation consumed for book %d: %w", item.bookID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit inventory reservation consumption: %w", err)
	}
	return nil
}
