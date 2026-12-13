package catalog

import (
	"context"

	catalogv1 "bookstore/gen/go/catalog/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type BookReader interface {
	ListActiveBooks(ctx context.Context) ([]Book, error)
	GetActiveBooksByIDs(ctx context.Context, ids []int64) ([]Book, error)
}

// GRPCServer реализует gRPC-интерфейс сервиса каталога.
type GRPCServer struct {
	catalogv1.UnimplementedCatalogServiceServer
	books BookReader
}

func NewGRPCServer(books BookReader) *GRPCServer {
	return &GRPCServer{books: books}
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
