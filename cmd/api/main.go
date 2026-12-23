package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/example/liveshift/internal/api"
	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
	"github.com/go-chi/chi/v5"
)


func main() {
	cfg := config.MustLoadConfig()

	ctx := context.Background()

	// Initialize database store
	s, err := store.NewStore(cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("failed to create store: %v", err)
	}
	defer s.Close()

	// Run migrations (schema init)
	if err := s.Migrate(ctx); err != nil {
		log.Fatalf("failed to migrate schema: %v", err)
	}

	// Initialize API handler
	h := api.NewHandler(s)

	// Set up router
	r := chi.NewRouter()
	api.RegisterRoutes(r, h)

	// Start server
	port := cfg.ServerAddress()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("LiveShift API starting on %s", port)
		if err := http.ListenAndServe(port, r); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	// Wait for interrupt signal
	<-stop
	log.Println(" shutting down...")
}