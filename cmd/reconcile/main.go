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
	batchSize := flag.Int("batch", 100, "batch size for reconcile")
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
		cp, err := s.GetReconcileCheckpoint(ctx, t)
		if err != nil {
			logger.Warn("could not read reconcile checkpoint", slog.String("table", t), slog.Any("error", err))
			continue
		}
		logger.Debug("reconcile checkpoint loaded", slog.String("table", t), slog.Int("last_id", cp))
	}

	logger.Info("starting reconcile", slog.String("phase", "3"))
	start := time.Now()
	diffs, err := s.ReconcileV1V2(ctx, *batchSize)
	if err != nil {
		logger.Error("reconcile failed", slog.Any("error", err))
		os.Exit(1)
	}

	totalMissing := 0
	totalExtra := 0
	for _, d := range diffs {
		logger.Info("table reconciled",
			slog.String("table", d.Table),
			slog.Int("v1_count", d.V1Count),
			slog.Int("v2_count", d.V2Count),
			slog.Int("missing_in_v2", d.Missing),
			slog.Int("extra_in_v2", d.Extra),
		)
		totalMissing += d.Missing
		totalExtra += d.Extra
	}

	logger.Info("reconcile done",
		slog.Int("tables", len(diffs)),
		slog.Int("total_missing", totalMissing),
		slog.Int("total_extra", totalExtra),
		slog.Duration("elapsed", time.Since(start)),
	)

	fmt.Println("reconcile finished")
}

func newLogger(format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
