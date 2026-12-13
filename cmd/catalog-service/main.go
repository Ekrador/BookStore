package main

import (
	"context"
	"log"
	"net"
	"os"
	"time"

	"bookstore/internal/catalog"
	"bookstore/internal/healthserver"

	catalogv1 "bookstore/gen/go/catalog/v1"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
)

func main() {
	if healthserver.IsHealthcheck() {
		if err := healthserver.Run("catalog-service"); err != nil {
			log.Fatal(err)
		}
		return
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	grpcAddr := os.Getenv("GRPC_ADDR")
	if grpcAddr == "" {
		log.Fatal("GRPC_ADDR is required")
	}

	startupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(startupCtx, databaseURL)
	if err != nil {
		log.Fatalf("create PostgreSQL connection pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(startupCtx); err != nil {
		log.Fatalf("connect to catalog_db: %v", err)
	}

	repository := catalog.NewPostgresRepository(pool)
	// Это первичная тестовая проверка: убеждаемся, что сервис может прочитать каталог из БД.
	books, err := repository.ListActiveBooks(startupCtx)
	if err != nil {
		log.Fatalf("read books from catalog_db: %v", err)
	}
	log.Printf("connected to catalog_db; read %d active books", len(books))

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()
	go runReservationExpiry(workerCtx, repository)

	listener, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		log.Fatalf("listen for gRPC on %s: %v", grpcAddr, err)
	}
	grpcServer := grpc.NewServer()
	catalogv1.RegisterCatalogServiceServer(grpcServer, catalog.NewGRPCServer(repository))
	go func() {
		log.Printf("catalog gRPC server listening on %s", grpcAddr)
		if err := grpcServer.Serve(listener); err != nil {
			log.Printf("catalog gRPC server stopped: %v", err)
		}
	}()
	defer grpcServer.GracefulStop()

	if err := healthserver.Run("catalog-service"); err != nil {
		grpcServer.Stop()
		log.Fatal(err)
	}
}

func runReservationExpiry(ctx context.Context, repository *catalog.PostgresRepository) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	expireExpiredReservations(ctx, repository)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			expireExpiredReservations(ctx, repository)
		}
	}
}

func expireExpiredReservations(ctx context.Context, repository *catalog.PostgresRepository) {
	expireCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := repository.ReleaseExpiredReservations(expireCtx); err != nil {
		log.Printf("release expired inventory reservations: %v", err)
	}
}
