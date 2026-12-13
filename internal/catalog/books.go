package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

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
