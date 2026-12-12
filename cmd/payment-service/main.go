package main

import (
	"bookstore/internal/healthserver"
	"log"
)

func main() {
	if err := healthserver.Run("payment-service"); err != nil {
		log.Fatal(err)
	}
}
