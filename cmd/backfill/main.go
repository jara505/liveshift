package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
)

func main() {
	batchSize := flag.Int("batch", 100, "batch size for backfill")
	logFormat := flag.String("log-format", "json", "log format: json or text")
	flag.Parse()
	if *batchSize <= 0 {
		*batchSize = 100
	}

	logger := newLogger(*logFormat)
	slog.SetDefault(logger)

	cfg := config.MustLoadConfig()

	s, err := store.NewWorkerStore(cfg.DatabaseURL())
	if err != nil {
		logger.Error("failed to create store", slog.Any("error", err))
		os.Exit(1)
	}
	defer s.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		logger.Warn("signal received, stopping after current batch")
		cancel()
	}()

	if err := s.Migrate(ctx); err != nil {
		logger.Error("failed to migrate schema", slog.Any("error", err))
		os.Exit(1)
	}

	for _, t := range []string{"channels", "messages", "members", "reactions"} {
		cp, err := s.GetBackfillCheckpoint(ctx, t)
		if err != nil {
			logger.Warn("could not read checkpoint", slog.String("table", t), slog.Any("error", err))
			continue
		}
		logger.Debug("checkpoint loaded", slog.String("table", t), slog.Int("last_id", cp))
	}

	logger.Info("starting backfill", slog.String("phase", "2"))
	start := time.Now()
	copied, err := s.BackfillV1ToV2(ctx, *batchSize)
	if err != nil {
		logger.Error("backfill failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("backfill done",
		slog.Int("rows_processed", copied),
		slog.Duration("elapsed", time.Since(start)),
	)

	if err := s.SetMigrationState(ctx, "fase_2", "completed"); err != nil {
		logger.Warn("could not update migration state", slog.Any("error", err))
	}

	fmt.Println("backfill finished")
}

func newLogger(format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
