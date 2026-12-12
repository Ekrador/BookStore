package main

import (
	"context"
	"log"
	"os"
	"time"

	"bookstore/internal/catalog"
	"bookstore/internal/healthserver"

	"github.com/jackc/pgx/v5/pgxpool"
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
	books, err := repository.ListActiveBooks(startupCtx)
	if err != nil {
		log.Fatalf("read books from catalog_db: %v", err)
	}
	log.Printf("connected to catalog_db; read %d active books", len(books))

	if err := healthserver.Run("catalog-service"); err != nil {
		log.Fatal(err)
	}
}
