package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"time"

	catalogv1 "bookstore/gen/go/catalog/v1"
	"bookstore/internal/healthserver"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func main() {
	if healthserver.IsHealthcheck() {
		if err := healthserver.Run("api-gateway"); err != nil {
			log.Fatal(err)
		}
		return
	}

	catalogGRPCAddr := os.Getenv("CATALOG_GRPC_ADDR")
	if catalogGRPCAddr == "" {
		log.Fatal("CATALOG_GRPC_ADDR is required")
	}

	conn, err := grpc.NewClient(
		catalogGRPCAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create catalog gRPC client: %v", err)
	}
	defer conn.Close()

	catalogClient := catalogv1.NewCatalogServiceClient(conn)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/books", listBooksHandler(catalogClient))

	if err := healthserver.RunWithHandler("api-gateway", mux); err != nil {
		log.Fatal(err)
	}
}

type bookResponse struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Author   string `json:"author"`
	Price    string `json:"price"`
	IsActive bool   `json:"is_active"`
	ImageURL string `json:"image_url"`
}

func listBooksHandler(client catalogv1.CatalogServiceClient) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		response, err := client.ListActiveBooks(ctx, &catalogv1.ListActiveBooksRequest{})
		if err != nil {
			if status.Code(err) == codes.DeadlineExceeded {
				writeJSONError(w, http.StatusGatewayTimeout, "Каталог не ответил вовремя")
				return
			}
			log.Printf("request catalog books over gRPC: %v", err)
			writeJSONError(w, http.StatusBadGateway, "Не удалось получить каталог")
			return
		}

		books := make([]bookResponse, 0, len(response.GetBooks()))
		for _, book := range response.GetBooks() {
			books = append(books, bookResponse{
				ID:       book.GetId(),
				Title:    book.GetTitle(),
				Author:   book.GetAuthor(),
				Price:    book.GetPrice(),
				IsActive: book.GetIsActive(),
				ImageURL: bookImageURL(book.GetImageKey()),
			})
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(books); err != nil {
			log.Printf("encode catalog response: %v", err)
		}
	}
}

func bookImageURL(imageKey string) string {
	if imageKey == "" {
		return ""
	}
	return "/images/" + url.PathEscape(imageKey)
}

func writeJSONError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
