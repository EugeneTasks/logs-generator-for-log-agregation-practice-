package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	service := os.Getenv("SERVICE_NAME")
	if service == "" {
		service = "go-service"
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	log.SetFlags(0)

	s := newServer(service)
	srv := &http.Server{
		Addr:    addr,
		Handler: s.routes(),
	}

	// Неблокирующий старт
	log.Printf("%s listening on %s", service, addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}