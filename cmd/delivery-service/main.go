package main

import (
	"bookstore/internal/healthserver"
	"log"
)

func main() {
	if err := healthserver.Run("delivery-service"); err != nil {
		log.Fatal(err)
	}
}
