package main

import (
	"log"
	"net/http"
	"os"

	"source-asia/catalog"
	"source-asia/ratelimit"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	rlStore := ratelimit.NewStore()
	rlHandler := ratelimit.NewHandler(rlStore)

	catStore := catalog.NewStore()
	catHandler := catalog.NewHandler(catStore)

	mux := http.NewServeMux()

	// Part 1 — rate-limited request
	mux.HandleFunc("POST /request", rlHandler.HandleRequest)
	mux.HandleFunc("GET /stats", rlHandler.HandleStats)

	// Part 2 — product catalog
	mux.HandleFunc("POST /products", catHandler.HandleCreate)
	mux.HandleFunc("GET /products", catHandler.HandleList)
	mux.HandleFunc("GET /products/{id}", catHandler.HandleGet)
	mux.HandleFunc("POST /products/{id}/media", catHandler.HandleAddMedia)

	addr := ":" + port
	log.Printf("server listening on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}
