package main

import (
	"log"
	"net/http"
	"time"

	"wakebox/relay/internal/api"
	"wakebox/relay/internal/queue"
)

func main() {
	q := queue.New()
	handler := api.NewRouter(q, 25*time.Second)

	addr := ":8080"
	log.Printf("relay listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
