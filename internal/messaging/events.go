package messaging

import (
	"encoding/json"
	"fmt"
	"time"
	"uuid"
)

const (
	PaymentCommandsTopic = "bookstore.payment.commands"
	PaymentEventsTopic   = "bookstore.payment.events"
	PaymentRequested     = "PaymentRequested"
	PaymentSucceeded     = "PaymentSucceeded"
)

// Event — общий формат сообщений для потока оплаты.
type Event struct {
	EventID       string    `json:"event_id"`
	EventType     string    `json:"event_type"`
	OrderID       string    `json:"order_id"`
	AmountKopecks int64     `json:"amount_kopecks"`
	OccurredAt    time.Time `json:"occurred_at"`
}

func NewEvent(eventType, orderID string, amountKopecks int64) Event {
	return Event{
		EventID: uuid.NewV4().String(), EventType: eventType, OrderID: orderID,
		AmountKopecks: amountKopecks, OccurredAt: time.Now().UTC(),
	}
}

func (e Event) Marshal() ([]byte, error) {
	if !IsUUID(e.EventID) || !IsUUID(e.OrderID) || e.EventType == "" || e.AmountKopecks < 0 {
		return nil, fmt.Errorf("некорректное событие оплаты")
	}
	return json.Marshal(e)
}

func ParseEvent(value []byte) (Event, error) {
	var event Event
	if err := json.Unmarshal(value, &event); err != nil {
		return Event{}, fmt.Errorf("decode payment event: %w", err)
	}
	if _, err := event.Marshal(); err != nil {
		return Event{}, err
	}
	return event, nil
}

func NewUUID() string {
	return uuid.NewV4().String()
}

func IsUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}
