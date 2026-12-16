package orders

import (
	"bookstore/internal/messaging"
	"context"
	"time"
)

const (
	PendingStock      = "PENDING_STOCK"
	PendingPayment    = "PENDING_PAYMENT"
	PaymentProcessing = "PAYMENT_PROCESSING"
	Paid              = "PAID"
	Rejected          = "REJECTED"
)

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
	ID                string    `json:"id"`
	CustomerSessionID string    `json:"-"`
	Status            string    `json:"status"`
	CustomerEmail     string    `json:"customer_email"`
	RecipientName     string    `json:"recipient_name"`
	RecipientPhone    string    `json:"recipient_phone"`
	ShippingAddress   string    `json:"shipping_address"`
	TotalKopecks      int64     `json:"total_kopecks"`
	CreatedAt         time.Time `json:"created_at"`
	Items             []Item    `json:"items"`
}

type Repository interface {
	Create(ctx context.Context, id, idempotencyKey string, order Order) (Order, bool, error)
	ListBySession(ctx context.Context, sessionID string) ([]Order, error)
	UpdateStatus(ctx context.Context, orderID, newStatus, reason string) error
	RequestPayment(ctx context.Context, orderID, sessionID string) (string, error)
	ProcessPaymentResult(ctx context.Context, event messaging.Event) error
}

type BookReader interface {
	GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]Book, error)
}

type ReservationItem struct {
	BookID   int64
	Quantity int32
}

type InventoryAvailabilityIssue struct {
	BookID            int64  `json:"book_id"`
	RequestedQuantity int32  `json:"requested_quantity"`
	AvailableQuantity int32  `json:"available_quantity"`
	Reason            string `json:"reason"`
}

type CartLine struct {
	BookID   int64 `json:"book_id"`
	Quantity int   `json:"quantity"`
}

type CartStore interface {
	Get(ctx context.Context, sessionID string) ([]CartLine, error)
	Put(ctx context.Context, sessionID string, items []CartLine) error
}

type Catalog interface {
	BookReader
	ReserveInventory(ctx context.Context, orderID string, items []ReservationItem) (bool, []InventoryAvailabilityIssue, error)
}
