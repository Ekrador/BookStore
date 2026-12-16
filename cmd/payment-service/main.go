package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bookstore/internal/healthserver"
	"bookstore/internal/messaging"
	"bookstore/internal/payments"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if healthserver.IsHealthcheck() {
		if err := healthserver.Run("payment-service"); err != nil {
			log.Fatal(err)
		}
		return
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	brokers := os.Getenv("KAFKA_BROKERS")
	if brokers == "" {
		log.Fatal("KAFKA_BROKERS is required")
	}

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	pool, err := pgxpool.New(startupCtx, databaseURL)
	if err != nil {
		cancelStartup()
		log.Fatalf("create PostgreSQL connection pool: %v", err)
	}
	if err := pool.Ping(startupCtx); err != nil {
		cancelStartup()
		pool.Close()
		log.Fatalf("connect to payments_db: %v", err)
	}
	cancelStartup()
	defer pool.Close()

	repository := payments.NewPostgresRepository(pool)
	writer := messaging.NewWriter(brokers, messaging.PaymentEventsTopic)
	defer writer.Close()
	reader := messaging.NewReader(brokers, messaging.PaymentCommandsTopic, "bookstore-payment-service")

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go messaging.RunOutbox(ctx, pool, writer, log.Default())
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		messaging.RunConsumer(ctx, reader, log.Default(), func(messageCtx context.Context, message messaging.Message) error {
			event, err := messaging.ParseEvent(message.Value)
			if err != nil {
				return err
			}
			if event.EventType != messaging.PaymentRequested {
				log.Printf("skip unexpected payment command type %q", event.EventType)
				return nil
			}
			processed, err := repository.IsEventProcessed(messageCtx, event.EventID)
			if err != nil || processed {
				return err
			}
			if err := waitForMockAcquiring(messageCtx); err != nil {
				return err
			}
			return repository.RecordSuccessfulPayment(messageCtx, event)
		})
	}()

	if err := healthserver.RunWithHandler("payment-service", http.NotFoundHandler()); err != nil {
		cancel()
		<-consumerDone
		log.Fatal(err)
	}
	cancel()
	<-consumerDone
}

func waitForMockAcquiring(ctx context.Context) error {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
