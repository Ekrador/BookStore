package main

import (
	"bookstore/internal/healthserver"
	"log"
)

func main() {
	if err := healthserver.Run("order-service"); err != nil {
		log.Fatal(err)
	}
}
