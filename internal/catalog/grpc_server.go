package catalog

import (
	"context"
	"errors"
	"strings"
	"uuid"

	catalogv1 "bookstore/gen/go/catalog/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type BookReader interface {
	ListActiveBooks(ctx context.Context) ([]Book, error)
	GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]Book, error)
}

type InventoryReserver interface {
	ReserveInventory(ctx context.Context, orderID string, items []ReservationItem) (bool, []InventoryAvailabilityIssue, error)
	ConsumeReservation(ctx context.Context, orderID string) error
}

type Repository interface {
	BookReader
	InventoryReserver
}

// GRPCServer реализует gRPC-интерфейс сервиса каталога.
type GRPCServer struct {
	catalogv1.UnimplementedCatalogServiceServer
	books Repository
}

func NewGRPCServer(books Repository) *GRPCServer {
	return &GRPCServer{books: books}
}

func (s *GRPCServer) ReserveInventory(ctx context.Context, request *catalogv1.ReserveInventoryRequest) (*catalogv1.ReserveInventoryResponse, error) {
	orderID := strings.TrimSpace(request.GetOrderId())
	if !isUUID(orderID) {
		return nil, status.Error(codes.InvalidArgument, "идентификатор заказа должен быть UUID")
	}
	if len(request.GetItems()) == 0 || len(request.GetItems()) > 50 {
		return nil, status.Error(codes.InvalidArgument, "передайте от 1 до 50 позиций заказа")
	}

	items := make([]ReservationItem, 0, len(request.GetItems()))
	seen := make(map[int64]struct{}, len(request.GetItems()))
	for _, item := range request.GetItems() {
		if item.GetBookId() <= 0 || item.GetQuantity() <= 0 || item.GetQuantity() > 100 {
			return nil, status.Error(codes.InvalidArgument, "ID книги должен быть положительным, количество — от 1 до 100")
		}
		if _, ok := seen[item.GetBookId()]; ok {
			return nil, status.Error(codes.InvalidArgument, "книга не должна повторяться в списке позиций")
		}
		seen[item.GetBookId()] = struct{}{}
		items = append(items, ReservationItem{BookID: item.GetBookId(), Quantity: item.GetQuantity()})
	}

	reserved, issues, err := s.books.ReserveInventory(ctx, orderID, items)
	if err != nil {
		switch {
		case errors.Is(err, ErrReservationConflict):
			return nil, status.Error(codes.AlreadyExists, "для заказа уже существует другое резервирование")
		default:
			return nil, status.Errorf(codes.Internal, "зарезервировать остатки: %v", err)
		}
	}
	response := &catalogv1.ReserveInventoryResponse{Reserved: reserved}
	for _, issue := range issues {
		response.Issues = append(response.Issues, &catalogv1.InventoryAvailabilityIssue{
			BookId: issue.BookID, RequestedQuantity: issue.RequestedQuantity,
			AvailableQuantity: issue.AvailableQuantity, Reason: issue.Reason,
		})
	}
	return response, nil
}

func (s *GRPCServer) ConsumeReservation(ctx context.Context, request *catalogv1.ConsumeReservationRequest) (*catalogv1.ConsumeReservationResponse, error) {
	orderID := strings.TrimSpace(request.GetOrderId())
	if !isUUID(orderID) {
		return nil, status.Error(codes.InvalidArgument, "идентификатор заказа должен быть UUID")
	}
	if err := s.books.ConsumeReservation(ctx, orderID); err != nil {
		switch {
		case errors.Is(err, ErrReservationNotFound):
			return nil, status.Error(codes.NotFound, "резерв заказа не найден")
		case errors.Is(err, ErrReservationConflict):
			return nil, status.Error(codes.FailedPrecondition, "резерв заказа уже освобождён или имеет некорректное состояние")
		default:
			return nil, status.Errorf(codes.Internal, "списать зарезервированные остатки: %v", err)
		}
	}
	return &catalogv1.ConsumeReservationResponse{Consumed: true}, nil
}

func (s *GRPCServer) ListActiveBooks(ctx context.Context, _ *catalogv1.ListActiveBooksRequest) (*catalogv1.ListActiveBooksResponse, error) {
	books, err := s.books.ListActiveBooks(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "прочитать активные книги: %v", err)
	}

	response := &catalogv1.ListActiveBooksResponse{
		Books: make([]*catalogv1.Book, 0, len(books)),
	}
	for _, book := range books {
		response.Books = append(response.Books, &catalogv1.Book{
			Id:                book.ID,
			Title:             book.Title,
			Author:            book.Author,
			PriceKopecks:      book.PriceKopecks,
			IsActive:          book.IsActive,
			ImageKey:          book.ImageKey,
			AvailableQuantity: book.AvailableQuantity,
		})
	}

	return response, nil
}

func (s *GRPCServer) GetActiveBooksByIDs(ctx context.Context, request *catalogv1.GetActiveBooksByIDsRequest) (*catalogv1.GetActiveBooksByIDsResponse, error) {
	ids := request.GetIds()
	if len(ids) == 0 || len(ids) > 50 {
		return nil, status.Error(codes.InvalidArgument, "передайте от 1 до 50 идентификаторов книг")
	}
	for _, id := range ids {
		if id <= 0 {
			return nil, status.Error(codes.InvalidArgument, "идентификаторы книг должны быть положительными")
		}
	}

	books, err := s.books.GetActiveBooksByIDs(ctx, ids)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "прочитать активные книги по ID: %v", err)
	}

	response := &catalogv1.GetActiveBooksByIDsResponse{
		Books: make([]*catalogv1.Book, 0, len(books)),
	}
	for _, book := range books {
		response.Books = append(response.Books, &catalogv1.Book{
			Id:                book.ID,
			Title:             book.Title,
			Author:            book.Author,
			PriceKopecks:      book.PriceKopecks,
			IsActive:          book.IsActive,
			ImageKey:          book.ImageKey,
			AvailableQuantity: book.AvailableQuantity,
		})
	}

	return response, nil
}

func isUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}
