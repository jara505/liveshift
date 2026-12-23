package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	amount := flag.Int("amount", 10, "number of records to seed per entity")
	flag.Parse()

	cfg := config.MustLoadConfig()

	// Override seed amount from env if set
	if cfg.SeedAmount > 0 {
		*amount = cfg.SeedAmount
	}

	s, err := store.NewStore(cfg.DatabaseURL())
	if err != nil {
		log.Fatalf("failed to create store: %v", err)
	}
	defer s.Close()

	// Run migrations
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		log.Fatalf("failed to migrate schema: %v", err)
	}

	// Seed channels
	log.Printf("seeding %d channels...", *amount)
	for i := 0; i < *amount; i++ {
		name := fmt.Sprintf("channel-%d", i+1)
		if _, err := s.CreateChannel(ctx, name); err != nil {
			log.Printf("failed to create channel %s: %v", name, err)
		}
	}
	log.Println("channels seeded")

	// Seed members
	log.Printf("seeding %d members...", *amount)
	for i := 0; i < *amount; i++ {
		channelID := i + 1
		userID := i + 1
		if err := s.JoinChannel(ctx, channelID, userID, "member"); err != nil {
			log.Printf("failed to join member to channel %d: %v", channelID, err)
		}
	}
	log.Println("members seeded")

	// Seed messages
	log.Printf("seeding %d messages...", *amount)
	for i := 0; i < *amount; i++ {
		channelID := (i % *amount) + 1
		authorID := i + 1
		content := fmt.Sprintf("message content %d", i+1)
		if _, err := s.PostMessage(ctx, channelID, authorID, content); err != nil {
			log.Printf("failed to post message %d: %v", i, err)
		}
	}
	log.Println("messages seeded")

	// Seed reactions
	log.Printf("seeding %d reactions...", *amount)
	for i := 0; i < *amount; i++ {
		msgID := i + 1
		userID := i + 1
		emoji := []string{"👍", "🔥", "😂", "😍", "🥺"}[i%5]
		if err := s.AddReaction(ctx, msgID, userID, emoji); err != nil {
			log.Printf("failed to add reaction to message %d: %v", msgID, err)
		}
	}
	log.Println("reactions seeded")

	// Seed extra messages for pagination testing
	log.Printf("seeding extra messages for pagination...")
	for i := *amount; i < *amount*2; i++ {
		channelID := (i % *amount) + 1
		authorID := i + 1
		content := fmt.Sprintf("extra message %d", i+1)
		if _, err := s.PostMessage(ctx, channelID, authorID, content); err != nil {
			log.Printf("failed to post extra message %d: %v", i, err)
		}
	}
	log.Println("extra messages seeded")

	// Output seed metadata
	output := map[string]interface{}{
		"seed":      os.Getenv("SEED"),
		"channels":  *amount,
		"members":   *amount,
		"messages":  *amount * 2,
		"reactions": *amount,
	}
	data, _ := json.Marshal(output)
	fmt.Println("seed metadata:", string(data))
}