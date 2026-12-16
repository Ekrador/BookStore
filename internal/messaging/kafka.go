package messaging

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/segmentio/kafka-go"
)

type Message = kafka.Message

func NewWriter(brokers, topic string) *kafka.Writer {
	return &kafka.Writer{
		Addr:         kafka.TCP(brokers),
		Topic:        topic,
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		Async:        false,
	}
}

func NewReader(brokers, topic, groupID string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{brokers},
		Topic:       topic,
		GroupID:     groupID,
		MinBytes:    1,
		MaxBytes:    10e6,
		StartOffset: kafka.FirstOffset,
	})
}

// RunOutbox публикует по одному событию и помечает его отправленным в той же транзакции БД.
// При сбое между отправкой и отметкой событие может прийти повторно, поэтому consumer обязан быть идемпотентным.
func RunOutbox(ctx context.Context, pool *pgxpool.Pool, writer *kafka.Writer, logger *log.Logger) {
	for ctx.Err() == nil {
		published, err := publishNext(ctx, pool, writer)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Printf("publish Kafka outbox event: %v", err)
			if !pause(ctx, time.Second) {
				return
			}
			continue
		}
		if !published && !pause(ctx, 500*time.Millisecond) {
			return
		}
	}
}

func publishNext(ctx context.Context, pool *pgxpool.Pool, writer *kafka.Writer) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var eventID, aggregateID string
	var payload []byte
	err = tx.QueryRow(ctx, `
		SELECT event_id::text, aggregate_id, payload
		FROM outbox
		WHERE published_at IS NULL
		ORDER BY created_at, event_id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`).Scan(&eventID, &aggregateID, &payload)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return false, err
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}

	message := kafka.Message{Key: []byte(aggregateID), Value: payload, Time: time.Now().UTC()}
	if err := writer.WriteMessages(ctx, message); err != nil {
		if _, updateErr := tx.Exec(ctx, `
			UPDATE outbox SET attempts = attempts + 1, last_error = $2 WHERE event_id = $1::uuid
		`, eventID, err.Error()); updateErr != nil {
			return false, updateErr
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return false, commitErr
		}
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE outbox
		SET published_at = now(), attempts = attempts + 1, last_error = NULL
		WHERE event_id = $1::uuid
	`, eventID); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// RunConsumer обрабатывает сообщения по порядку и подтверждает смещение Kafka только после успеха.
func RunConsumer(ctx context.Context, reader *kafka.Reader, logger *log.Logger, handle func(context.Context, kafka.Message) error) {
	defer reader.Close()
	for ctx.Err() == nil {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Printf("read Kafka message: %v", err)
			if !pause(ctx, time.Second) {
				return
			}
			continue
		}

		for ctx.Err() == nil {
			if err := handle(ctx, message); err != nil {
				logger.Printf("process Kafka message at offset %d: %v", message.Offset, err)
				if !pause(ctx, time.Second) {
					return
				}
				continue
			}
			if err := reader.CommitMessages(ctx, message); err != nil {
				logger.Printf("commit Kafka message at offset %d: %v", message.Offset, err)
				if !pause(ctx, time.Second) {
					return
				}
				continue
			}
			break
		}
	}
}

func pause(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
