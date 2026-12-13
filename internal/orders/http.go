package orders

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxRequestBytes       = 1 << 20
	maxOrderItems         = 50
	maxQuantity           = 100
	maxOrderAmountKopecks = int64(999999999999)
)

type HTTPHandler struct {
	repository Repository
	books      BookReader
}

func NewHTTPHandler(repository Repository, books BookReader) *HTTPHandler {
	return &HTTPHandler{repository: repository, books: books}
}

type createOrderRequest struct {
	CustomerEmail   string `json:"customer_email"`
	RecipientName   string `json:"recipient_name"`
	RecipientPhone  string `json:"recipient_phone"`
	ShippingAddress string `json:"shipping_address"`
	Items           []struct {
		BookID   int64 `json:"book_id"`
		Quantity int   `json:"quantity"`
	} `json:"items"`
}

func (h *HTTPHandler) CreateOrder(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	var request createOrderRequest
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректное тело запроса")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "В запросе должен быть один JSON-объект")
		return
	}

	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !isUUID(idempotencyKey) {
		writeError(w, http.StatusBadRequest, "Передайте UUID в заголовке Idempotency-Key")
		return
	}
	if message := validateCustomer(request); message != "" {
		writeError(w, http.StatusBadRequest, message)
		return
	}
	if len(request.Items) == 0 || len(request.Items) > maxOrderItems {
		writeError(w, http.StatusBadRequest, "В заказе должно быть от 1 до 50 позиций")
		return
	}

	requested := make(map[int64]struct{}, len(request.Items))
	bookIDs := make([]int64, 0, len(request.Items))
	for _, item := range request.Items {
		if item.BookID <= 0 || item.Quantity < 1 || item.Quantity > maxQuantity {
			writeError(w, http.StatusBadRequest, "Укажите положительный ID книги и количество от 1 до 100")
			return
		}
		if _, exists := requested[item.BookID]; exists {
			writeError(w, http.StatusBadRequest, "Не добавляйте одну книгу в заказ несколько раз")
			return
		}
		requested[item.BookID] = struct{}{}
		bookIDs = append(bookIDs, item.BookID)
	}

	catalogCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	books, err := h.books.GetActiveBooksByIDs(catalogCtx, bookIDs)
	if err != nil {
		if status.Code(err) == codes.DeadlineExceeded {
			writeError(w, http.StatusGatewayTimeout, "Каталог не ответил вовремя")
			return
		}
		log.Printf("read requested books from catalog: %v", err)
		writeError(w, http.StatusBadGateway, "Не удалось проверить книги в каталоге")
		return
	}

	bookByID := make(map[int64]Book, len(books))
	for _, book := range books {
		bookByID[book.ID] = book
	}

	order := Order{
		Status:          PendingStock,
		CustomerEmail:   strings.TrimSpace(request.CustomerEmail),
		RecipientName:   strings.TrimSpace(request.RecipientName),
		RecipientPhone:  strings.TrimSpace(request.RecipientPhone),
		ShippingAddress: strings.TrimSpace(request.ShippingAddress),
		Items:           make([]Item, 0, len(request.Items)),
	}
	totalKopecks := int64(0)
	for _, requestedItem := range request.Items {
		book, exists := bookByID[requestedItem.BookID]
		if !exists {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Книга с ID %d отсутствует или неактивна", requestedItem.BookID))
			return
		}
		if int32(requestedItem.Quantity) > book.AvailableQuantity {
			writeError(w, http.StatusConflict, fmt.Sprintf("Для книги с ID %d в наличии только %d шт.", book.ID, book.AvailableQuantity))
			return
		}
		unitPriceKopecks := book.PriceKopecks
		if unitPriceKopecks < 0 {
			log.Printf("negative price for catalog book %d", book.ID)
			writeError(w, http.StatusInternalServerError, "В каталоге указана некорректная цена")
			return
		}
		quantity := int64(requestedItem.Quantity)
		if unitPriceKopecks > maxOrderAmountKopecks/quantity {
			writeError(w, http.StatusBadRequest, "Сумма заказа слишком велика")
			return
		}
		lineTotalKopecks := unitPriceKopecks * quantity
		if totalKopecks > maxOrderAmountKopecks-lineTotalKopecks {
			writeError(w, http.StatusBadRequest, "Сумма заказа слишком велика")
			return
		}
		totalKopecks += lineTotalKopecks
		order.Items = append(order.Items, Item{
			BookID:           book.ID,
			Title:            book.Title,
			Author:           book.Author,
			UnitPriceKopecks: unitPriceKopecks,
			Quantity:         requestedItem.Quantity,
			LineTotalKopecks: lineTotalKopecks,
		})
	}
	order.TotalKopecks = totalKopecks

	orderID, err := newUUID()
	if err != nil {
		log.Printf("generate order ID: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать заказ")
		return
	}

	createdOrder, created, err := h.repository.Create(r.Context(), orderID, idempotencyKey, order)
	if err != nil {
		log.Printf("save order: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось сохранить заказ")
		return
	}

	statusCode := http.StatusCreated
	if !created {
		statusCode = http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(createdOrder); err != nil {
		log.Printf("encode created order response: %v", err)
	}
}

func validateCustomer(request createOrderRequest) string {
	email := strings.TrimSpace(request.CustomerEmail)
	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || parsedEmail.Address != email || len(email) > 320 {
		return "Укажите корректный адрес электронной почты"
	}
	if name := strings.TrimSpace(request.RecipientName); name == "" || len(name) > 160 {
		return "Укажите имя получателя длиной не более 160 символов"
	}
	phone := strings.TrimSpace(request.RecipientPhone)
	if len(phone) < 6 || len(phone) > 40 {
		return "Укажите телефон длиной от 6 до 40 символов"
	}
	address := strings.TrimSpace(request.ShippingAddress)
	if len(address) < 5 || len(address) > 2000 {
		return "Укажите адрес доставки длиной от 5 до 2000 символов"
	}
	return ""
}

func isUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, character := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if character != '-' {
				return false
			}
			continue
		}
		if !((character >= '0' && character <= '9') ||
			(character >= 'a' && character <= 'f') ||
			(character >= 'A' && character <= 'F')) {
			return false
		}
	}
	return true
}

func newUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func writeError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
