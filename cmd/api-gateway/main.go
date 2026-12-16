package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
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
	orderServiceAddr := os.Getenv("ORDER_SERVICE_ADDR")
	if orderServiceAddr == "" {
		log.Fatal("ORDER_SERVICE_ADDR is required")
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
	mux.HandleFunc("GET /api/orders", orderServiceHandler(orderServiceAddr, http.MethodGet, "/orders"))
	mux.HandleFunc("POST /api/orders", orderServiceHandler(orderServiceAddr, http.MethodPost, "/orders"))
	mux.HandleFunc("POST /api/orders/{orderID}/pay", func(w http.ResponseWriter, r *http.Request) {
		path := "/orders/" + url.PathEscape(r.PathValue("orderID")) + "/pay"
		orderServiceHandler(orderServiceAddr, http.MethodPost, path)(w, r)
	})
	mux.HandleFunc("GET /api/cart", orderServiceHandler(orderServiceAddr, http.MethodGet, "/cart"))
	mux.HandleFunc("PUT /api/cart", orderServiceHandler(orderServiceAddr, http.MethodPut, "/cart"))
	mux.HandleFunc("DELETE /api/cart", orderServiceHandler(orderServiceAddr, http.MethodDelete, "/cart"))

	if err := healthserver.RunWithHandler("api-gateway", mux); err != nil {
		log.Fatal(err)
	}
}

func orderServiceHandler(orderServiceAddr, method, path string) http.HandlerFunc {
	client := &http.Client{Timeout: 10 * time.Second}
	serviceURL := "http://" + strings.TrimRight(orderServiceAddr, "/") + path

	return func(w http.ResponseWriter, r *http.Request) {
		var body io.Reader
		if method != http.MethodGet {
			body = io.LimitReader(r.Body, 1<<20)
		}
		request, err := http.NewRequestWithContext(r.Context(), method, serviceURL, body)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Не удалось подготовить запрос заказа")
			return
		}
		request.Header.Set("Content-Type", r.Header.Get("Content-Type"))
		request.Header.Set("Idempotency-Key", r.Header.Get("Idempotency-Key"))
		request.Header.Set("Cookie", r.Header.Get("Cookie"))
		request.Header.Set("X-Forwarded-Proto", r.Header.Get("X-Forwarded-Proto"))

		response, err := client.Do(request)
		if err != nil {
			log.Printf("forward order request: %v", err)
			writeJSONError(w, http.StatusBadGateway, "Сервис заказов недоступен")
			return
		}
		defer response.Body.Close()

		if contentType := response.Header.Get("Content-Type"); contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		for _, cookie := range response.Cookies() {
			http.SetCookie(w, cookie)
		}
		w.WriteHeader(response.StatusCode)
		if _, err := io.Copy(w, io.LimitReader(response.Body, 1<<20)); err != nil {
			log.Printf("copy order service response: %v", err)
		}
	}
}

type bookResponse struct {
	ID                int64  `json:"id"`
	Title             string `json:"title"`
	Author            string `json:"author"`
	PriceKopecks      int64  `json:"price_kopecks"`
	IsActive          bool   `json:"is_active"`
	ImageURL          string `json:"image_url"`
	AvailableQuantity int32  `json:"available_quantity"`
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
				ID:                book.GetId(),
				Title:             book.GetTitle(),
				Author:            book.GetAuthor(),
				PriceKopecks:      book.GetPriceKopecks(),
				IsActive:          book.GetIsActive(),
				ImageURL:          bookImageURL(book.GetImageKey()),
				AvailableQuantity: book.GetAvailableQuantity(),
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
