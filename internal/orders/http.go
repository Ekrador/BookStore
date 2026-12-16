package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"uuid"

	"bookstore/internal/messaging"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxRequestBytes       = 1 << 20
	maxOrderItems         = 50
	maxQuantity           = 100
	maxOrderAmountKopecks = int64(999999999999)
	guestSessionCookie    = "bookstore_guest_session"
)

type HTTPHandler struct {
	repository Repository
	catalog    Catalog
	cartStore  CartStore
}

func NewHTTPHandler(repository Repository, catalog Catalog, cartStore CartStore) *HTTPHandler {
	return &HTTPHandler{repository: repository, catalog: catalog, cartStore: cartStore}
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
	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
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

	readCtx, cancelRead := context.WithTimeout(r.Context(), 3*time.Second)
	books, err := h.catalog.GetActiveBooksByIDs(readCtx, bookIDs)
	cancelRead()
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
		Status:            PendingPayment,
		CustomerSessionID: sessionID,
		CustomerEmail:     strings.TrimSpace(request.CustomerEmail),
		RecipientName:     strings.TrimSpace(request.RecipientName),
		RecipientPhone:    strings.TrimSpace(request.RecipientPhone),
		ShippingAddress:   strings.TrimSpace(request.ShippingAddress),
		Items:             make([]Item, 0, len(request.Items)),
	}
	availabilityIssues := make([]InventoryAvailabilityIssue, 0)
	totalKopecks := int64(0)
	for _, requestedItem := range request.Items {
		book, exists := bookByID[requestedItem.BookID]
		if !exists {
			availabilityIssues = append(availabilityIssues, InventoryAvailabilityIssue{
				BookID: requestedItem.BookID, RequestedQuantity: int32(requestedItem.Quantity),
				AvailableQuantity: 0, Reason: "unavailable",
			})
			continue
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
	if len(availabilityIssues) > 0 {
		writeAvailabilityError(w, "Некоторые книги больше недоступны. Корзина скорректирована по актуальным остаткам.", availabilityIssues)
		return
	}
	order.TotalKopecks = totalKopecks

	// Ключ идемпотентности одновременно задаёт стабильный ID операции резервирования.
	// Повтор запроса после сетевого сбоя сможет безопасно продолжить тот же сценарий.
	order.ID = idempotencyKey
	reserveItems := make([]ReservationItem, 0, len(order.Items))
	for _, item := range order.Items {
		reserveItems = append(reserveItems, ReservationItem{BookID: item.BookID, Quantity: int32(item.Quantity)})
	}
	reserveCtx, cancelReserve := context.WithTimeout(r.Context(), 3*time.Second)
	reserved, issues, reserveErr := h.catalog.ReserveInventory(reserveCtx, order.ID, reserveItems)
	deadlineExceeded := errors.Is(reserveCtx.Err(), context.DeadlineExceeded)
	cancelReserve()
	if reserveErr != nil {
		if status.Code(reserveErr) == codes.AlreadyExists {
			writeError(w, http.StatusConflict, "Ключ запроса уже использован для другой корзины")
			return
		}
		if status.Code(reserveErr) == codes.DeadlineExceeded || deadlineExceeded {
			writeError(w, http.StatusGatewayTimeout, "Проверка наличия заняла слишком много времени; попробуйте ещё раз")
			return
		}
		log.Printf("reserve inventory for request %s: %v", order.ID, reserveErr)
		writeError(w, http.StatusServiceUnavailable, "Не удалось проверить наличие; попробуйте ещё раз")
		return
	}
	if !reserved {
		writeAvailabilityError(w, "Корзина обновлена по актуальным остаткам. Проверьте изменения и оформите заказ ещё раз.", issues)
		return
	}

	createdOrder, created, err := h.repository.Create(r.Context(), order.ID, idempotencyKey, order)
	if err != nil {
		// Резерв остаётся привязан к ключу запроса: повтор с тем же ключом продолжит сохранение.
		log.Printf("save order after inventory reservation %s: %v", order.ID, err)
		writeError(w, http.StatusInternalServerError, "Остатки зарезервированы, но заказ не удалось сохранить. Повторите оформление")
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

func (h *HTTPHandler) ListOrders(w http.ResponseWriter, r *http.Request) {
	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
		return
	}

	orders, err := h.repository.ListBySession(r.Context(), sessionID)
	if err != nil {
		log.Printf("list orders for guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось загрузить заказы")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(orders); err != nil {
		log.Printf("encode customer orders: %v", err)
	}
}

func (h *HTTPHandler) PayOrder(w http.ResponseWriter, r *http.Request) {
	orderID := strings.TrimSpace(r.PathValue("orderID"))
	if !isUUID(orderID) {
		writeError(w, http.StatusBadRequest, "Некорректный идентификатор заказа")
		return
	}
	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
		return
	}
	statusValue, err := h.repository.RequestPayment(r.Context(), orderID, sessionID)
	if err != nil {
		switch {
		case errors.Is(err, ErrOrderNotFound):
			writeError(w, http.StatusNotFound, "Заказ не найден")
		case errors.Is(err, ErrPaymentNotAllowed):
			writeError(w, http.StatusConflict, "Этот заказ сейчас нельзя оплатить")
		default:
			log.Printf("request payment for order %s: %v", orderID, err)
			writeError(w, http.StatusInternalServerError, "Не удалось начать оплату")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}{ID: orderID, Status: statusValue})
}

type cartItemResponse struct {
	ID                int64  `json:"id"`
	Title             string `json:"title"`
	Author            string `json:"author"`
	PriceKopecks      int64  `json:"price_kopecks"`
	AvailableQuantity int32  `json:"available_quantity"`
	Quantity          int    `json:"quantity"`
}

type putCartRequest struct {
	Items []CartLine `json:"items"`
}

func (h *HTTPHandler) GetCart(w http.ResponseWriter, r *http.Request) {
	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
		return
	}

	lines, err := h.cartStore.Get(r.Context(), sessionID)
	if err != nil {
		log.Printf("read cart for guest session: %v", err)
		writeError(w, http.StatusServiceUnavailable, "Не удалось загрузить корзину")
		return
	}
	response := make([]cartItemResponse, 0, len(lines))
	if len(lines) > 0 {
		bookIDs := make([]int64, 0, len(lines))
		for _, line := range lines {
			bookIDs = append(bookIDs, line.BookID)
		}
		catalogCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		books, err := h.catalog.GetActiveBooksByIDs(catalogCtx, bookIDs)
		cancel()
		if err != nil {
			if status.Code(err) == codes.DeadlineExceeded {
				writeError(w, http.StatusGatewayTimeout, "Каталог не ответил вовремя")
				return
			}
			log.Printf("read books for guest cart: %v", err)
			writeError(w, http.StatusBadGateway, "Не удалось загрузить книги из корзины")
			return
		}

		bookByID := make(map[int64]Book, len(books))
		for _, book := range books {
			bookByID[book.ID] = book
		}
		for _, line := range lines {
			book, exists := bookByID[line.BookID]
			if !exists {
				response = append(response, cartItemResponse{
					ID: line.BookID, Title: fmt.Sprintf("Книга недоступна (ID %d)", line.BookID),
					AvailableQuantity: 0, Quantity: line.Quantity,
				})
				continue
			}
			response = append(response, cartItemResponse{
				ID: book.ID, Title: book.Title, Author: book.Author,
				PriceKopecks: book.PriceKopecks, AvailableQuantity: book.AvailableQuantity,
				Quantity: line.Quantity,
			})
		}
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("encode guest cart: %v", err)
	}
}

func (h *HTTPHandler) PutCart(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	decoder.DisallowUnknownFields()
	var request putCartRequest
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректное тело корзины")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "В запросе должен быть один JSON-объект")
		return
	}
	if len(request.Items) > maxOrderItems {
		writeError(w, http.StatusBadRequest, "В корзине может быть не более 50 разных книг")
		return
	}
	seen := make(map[int64]struct{}, len(request.Items))
	for _, item := range request.Items {
		if item.BookID <= 0 || item.Quantity < 1 || item.Quantity > maxQuantity {
			writeError(w, http.StatusBadRequest, "Для каждой книги укажите положительный ID и количество от 1 до 100")
			return
		}
		if _, exists := seen[item.BookID]; exists {
			writeError(w, http.StatusBadRequest, "Одна книга не должна повторяться в корзине")
			return
		}
		seen[item.BookID] = struct{}{}
	}

	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
		return
	}
	if err := h.cartStore.Put(r.Context(), sessionID, request.Items); err != nil {
		log.Printf("save cart for guest session: %v", err)
		writeError(w, http.StatusServiceUnavailable, "Не удалось сохранить корзину")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) ClearCart(w http.ResponseWriter, r *http.Request) {
	sessionID, err := ensureGuestSession(w, r)
	if err != nil {
		log.Printf("create guest session: %v", err)
		writeError(w, http.StatusInternalServerError, "Не удалось создать сессию магазина")
		return
	}
	if err := h.cartStore.Put(r.Context(), sessionID, nil); err != nil {
		log.Printf("clear cart for guest session: %v", err)
		writeError(w, http.StatusServiceUnavailable, "Не удалось очистить корзину")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func ensureGuestSession(w http.ResponseWriter, r *http.Request) (string, error) {
	if cookie, err := r.Cookie(guestSessionCookie); err == nil && isUUID(cookie.Value) {
		return strings.ToLower(cookie.Value), nil
	}

	sessionID := messaging.NewUUID()
	http.SetCookie(w, &http.Cookie{
		Name:     guestSessionCookie,
		Value:    sessionID,
		Path:     "/",
		Expires:  time.Now().Add(180 * 24 * time.Hour),
		MaxAge:   180 * 24 * 60 * 60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	})
	return sessionID, nil
}

func writeAvailabilityError(w http.ResponseWriter, message string, issues []InventoryAvailabilityIssue) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(struct {
		Error string                       `json:"error"`
		Items []InventoryAvailabilityIssue `json:"items"`
	}{Error: message, Items: issues})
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
	_, err := uuid.Parse(value)
	return err == nil
}

func writeError(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
