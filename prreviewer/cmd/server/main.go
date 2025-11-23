package main

import (
	"log"
	"net/http"
	"os"

	"prreviewer/internal/httpserver"
	"prreviewer/internal/storage"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	dsn := os.Getenv("DB_DSN")
	if dsn == "" {
		log.Fatal("DB_DSN is not set")
	}

	store, err := storage.NewStorage(dsn)
	if err != nil {
		log.Fatalf("failed to init storage: %v", err)
	}

	handler := httpserver.NewHandler(store)

	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
