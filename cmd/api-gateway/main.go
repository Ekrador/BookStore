package main

import (
	"bookstore/internal/healthserver"
	"log"
)

func main() {
	if err := healthserver.Run("api-gateway"); err != nil {
		log.Fatal(err)
	}
}
