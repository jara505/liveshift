package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
)

func main() {
	batchSize := flag.Int("batch", 100, "batch size for outbox processing")
	flag.Parse()
	if *batchSize <= 0 {
		*batchSize = 100
	}

	cfg := config.MustLoadConfig()

	s, err := store.NewWorkerStore(cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("failed to create store: %v", err)
	}
	defer s.Close()

	ctx := context.Background()

	// Run migrations
	if err := s.Migrate(ctx); err != nil {
		log.Fatalf("failed to migrate schema: %v", err)
	}

	// Phase 1: Drain outbox (dual-write worker)
	log.Println("starting outbox drain worker...")
	for {
		processed, err := s.ProcessOutboxBatch(ctx, *batchSize)
		if err != nil {
			log.Printf("outbox batch error: %v", err)
			time.Sleep(1 * time.Second)
			continue
		}
		if processed == 0 {
			log.Println("outbox drained (no pending entries)")
			break
		}
		log.Printf("processed %d outbox entries", processed)
		time.Sleep(100 * time.Millisecond)
	}

	// Phase 1 gate: 24h without sync errors (pending=0)
	open, err := s.IsGateOpen(ctx)
	if err != nil {
		log.Printf("gate check error: %v", err)
	} else if open {
		log.Println("gate is OPEN (24h with pending=0)")
	} else {
		pending, _ := s.CountPendingOutbox(ctx)
		log.Printf("gate is CLOSED: pending=%d", pending)
	}

	fmt.Println("worker finished")
}