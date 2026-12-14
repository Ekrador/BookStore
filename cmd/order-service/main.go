package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	catalogv1 "bookstore/gen/go/catalog/v1"
	"bookstore/internal/healthserver"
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
	bookReader := catalogBookReader{client: catalogv1.NewCatalogServiceClient(catalogConn)}
	cartStore := orders.NewRedisCartStore(redisClient, 30*24*time.Hour)
	handler := orders.NewHTTPHandler(repository, bookReader, cartStore)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", handler.CreateOrder)
	mux.HandleFunc("GET /orders", handler.ListOrders)
	mux.HandleFunc("GET /cart", handler.GetCart)
	mux.HandleFunc("PUT /cart", handler.PutCart)
	mux.HandleFunc("DELETE /cart", handler.ClearCart)

	if err := healthserver.RunWithHandler("order-service", mux); err != nil {
		log.Fatal(err)
	}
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
