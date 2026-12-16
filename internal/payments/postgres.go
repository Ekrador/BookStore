package payments

import (
	"context"
	"fmt"

	"bookstore/internal/messaging"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) IsEventProcessed(ctx context.Context, eventID string) (bool, error) {
	var processed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM inbox WHERE event_id = $1::uuid AND processed_at IS NOT NULL)
	`, eventID).Scan(&processed)
	if err != nil {
		return false, fmt.Errorf("check payment inbox: %w", err)
	}
	return processed, nil
}

// RecordSuccessfulPayment сохраняет результат эквайринга и событие outbox одной транзакцией.
func (r *PostgresRepository) RecordSuccessfulPayment(ctx context.Context, request messaging.Event) error {
	if request.EventType != messaging.PaymentRequested {
		return fmt.Errorf("unexpected payment command type %q", request.EventType)
	}

	resultEvent := messaging.NewEvent(messaging.PaymentSucceeded, request.OrderID, request.AmountKopecks)
	payload, err := resultEvent.Marshal()
	if err != nil {
		return err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin payment transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	insertInbox, err := tx.Exec(ctx, `
		INSERT INTO inbox (event_id, event_type)
		VALUES ($1::uuid, $2)
		ON CONFLICT (event_id) DO NOTHING
	`, request.EventID, request.EventType)
	if err != nil {
		return fmt.Errorf("record received payment command: %w", err)
	}
	if insertInbox.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit duplicate payment command: %w", err)
		}
		return nil
	}

	const saveAttempt = `
		INSERT INTO payment_attempts (
			id, order_id, attempt_number, idempotency_key, amount_kopecks,
			status, provider_reference, created_at, updated_at
		)
		VALUES ($1::uuid, $2::uuid, 1, $1::uuid, $3, 'SUCCEEDED', $4, now(), now())
	`
	if _, err := tx.Exec(ctx, saveAttempt, request.EventID, request.OrderID, request.AmountKopecks, "demo-"+request.EventID); err != nil {
		return fmt.Errorf("save successful payment attempt: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox (event_id, aggregate_id, event_type, payload)
		VALUES ($1::uuid, $2, $3, $4::jsonb)
	`, resultEvent.EventID, request.OrderID, resultEvent.EventType, payload); err != nil {
		return fmt.Errorf("save payment result to outbox: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE inbox SET processed_at = now() WHERE event_id = $1::uuid
	`, request.EventID); err != nil {
		return fmt.Errorf("mark payment command processed: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit successful payment: %w", err)
	}
	return nil
}
