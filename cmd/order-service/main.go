package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	catalogv1 "bookstore/gen/go/catalog/v1"
	"bookstore/internal/healthserver"
	"bookstore/internal/messaging"
	"bookstore/internal/orders"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	if healthserver.IsHealthcheck() {
		if err := healthserver.Run("order-service"); err != nil {
			log.Fatal(err)
		}
		return
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	catalogGRPCAddr := os.Getenv("CATALOG_GRPC_ADDR")
	if catalogGRPCAddr == "" {
		log.Fatal("CATALOG_GRPC_ADDR is required")
	}
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		log.Fatal("REDIS_ADDR is required")
	}
	brokers := os.Getenv("KAFKA_BROKERS")
	if brokers == "" {
		log.Fatal("KAFKA_BROKERS is required")
	}

	startupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(startupCtx, databaseURL)
	if err != nil {
		log.Fatalf("create PostgreSQL connection pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(startupCtx); err != nil {
		log.Fatalf("connect to orders_db: %v", err)
	}

	redisClient := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer redisClient.Close()
	if err := redisClient.Ping(startupCtx).Err(); err != nil {
		log.Fatalf("connect to Redis: %v", err)
	}

	catalogConn, err := grpc.NewClient(
		catalogGRPCAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create catalog gRPC client: %v", err)
	}
	defer catalogConn.Close()

	repository := orders.NewPostgresRepository(pool)
	catalogClient := catalogv1.NewCatalogServiceClient(catalogConn)
	bookReader := catalogBookReader{client: catalogClient}
	cartStore := orders.NewRedisCartStore(redisClient, 30*24*time.Hour)
	handler := orders.NewHTTPHandler(repository, bookReader, cartStore)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", handler.CreateOrder)
	mux.HandleFunc("POST /orders/{orderID}/pay", handler.PayOrder)
	mux.HandleFunc("GET /orders", handler.ListOrders)
	mux.HandleFunc("GET /cart", handler.GetCart)
	mux.HandleFunc("PUT /cart", handler.PutCart)
	mux.HandleFunc("DELETE /cart", handler.ClearCart)

	writer := messaging.NewWriter(brokers, messaging.PaymentCommandsTopic)
	defer writer.Close()
	reader := messaging.NewReader(brokers, messaging.PaymentEventsTopic, "bookstore-order-service")
	workerCtx, cancelWorkers := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	outboxDone := make(chan struct{})
	go func() {
		defer close(outboxDone)
		messaging.RunOutbox(workerCtx, pool, writer, log.Default())
	}()
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		messaging.RunConsumer(workerCtx, reader, log.Default(), func(messageCtx context.Context, message messaging.Message) error {
			event, err := messaging.ParseEvent(message.Value)
			if err != nil {
				return err
			}
			if event.EventType != messaging.PaymentSucceeded {
				log.Printf("skip unexpected payment event type %q", event.EventType)
				return nil
			}
			if _, err := catalogClient.ConsumeReservation(messageCtx, &catalogv1.ConsumeReservationRequest{OrderId: event.OrderID}); err != nil {
				return err
			}
			return repository.ProcessPaymentResult(messageCtx, event)
		})
	}()

	if err := healthserver.RunWithHandler("order-service", mux); err != nil {
		cancelWorkers()
		<-consumerDone
		<-outboxDone
		log.Fatal(err)
	}
	cancelWorkers()
	<-consumerDone
	<-outboxDone
}

type catalogBookReader struct {
	client catalogv1.CatalogServiceClient
}

func (r catalogBookReader) GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]orders.Book, error) {
	response, err := r.client.GetActiveBooksByIDs(ctx, &catalogv1.GetActiveBooksByIDsRequest{Ids: ids})
	if err != nil {
		return nil, err
	}

	books := make([]orders.Book, 0, len(response.GetBooks()))
	for _, book := range response.GetBooks() {
		books = append(books, orders.Book{
			ID:                book.GetId(),
			Title:             book.GetTitle(),
			Author:            book.GetAuthor(),
			PriceKopecks:      book.GetPriceKopecks(),
			AvailableQuantity: book.GetAvailableQuantity(),
		})
	}
	return books, nil
}

func (r catalogBookReader) ReserveInventory(ctx context.Context, orderID string, items []orders.ReservationItem) (bool, []orders.InventoryAvailabilityIssue, error) {
	request := &catalogv1.ReserveInventoryRequest{
		OrderId: orderID,
		Items:   make([]*catalogv1.ReserveInventoryItem, 0, len(items)),
	}
	for _, item := range items {
		request.Items = append(request.Items, &catalogv1.ReserveInventoryItem{
			BookId:   item.BookID,
			Quantity: item.Quantity,
		})
	}
	response, err := r.client.ReserveInventory(ctx, request)
	if err != nil {
		return false, nil, err
	}
	issues := make([]orders.InventoryAvailabilityIssue, 0, len(response.GetIssues()))
	for _, issue := range response.GetIssues() {
		issues = append(issues, orders.InventoryAvailabilityIssue{
			BookID: issue.GetBookId(), RequestedQuantity: issue.GetRequestedQuantity(),
			AvailableQuantity: issue.GetAvailableQuantity(), Reason: issue.GetReason(),
		})
	}
	return response.GetReserved(), issues, nil
}
