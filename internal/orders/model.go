package orders

import (
	"context"
	"time"
)

const PendingStock = "PENDING_STOCK"

type Book struct {
	ID                int64
	Title             string
	Author            string
	PriceKopecks      int64
	AvailableQuantity int32
}

type Item struct {
	BookID           int64  `json:"book_id"`
	Title            string `json:"title"`
	Author           string `json:"author"`
	UnitPriceKopecks int64  `json:"unit_price_kopecks"`
	Quantity         int    `json:"quantity"`
	LineTotalKopecks int64  `json:"line_total_kopecks"`
}

type Order struct {
	ID              string    `json:"id"`
	Status          string    `json:"status"`
	CustomerEmail   string    `json:"customer_email"`
	RecipientName   string    `json:"recipient_name"`
	RecipientPhone  string    `json:"recipient_phone"`
	ShippingAddress string    `json:"shipping_address"`
	TotalKopecks    int64     `json:"total_kopecks"`
	CreatedAt       time.Time `json:"created_at"`
	Items           []Item    `json:"items"`
}

type Repository interface {
	Create(ctx context.Context, id, idempotencyKey string, order Order) (Order, bool, error)
}

type BookReader interface {
	GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]Book, error)
}
