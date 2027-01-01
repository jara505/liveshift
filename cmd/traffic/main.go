package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/example/liveshift/internal/config"
	"github.com/example/liveshift/internal/store"
)

func main() {
	logFormat := flag.String("log-format", "json", "log format: json or text")
	trafficPct := flag.Int("pct", -1, "traffic percentage to v2 (0-100)")
	flag.Parse()

	if *trafficPct < 0 || *trafficPct > 100 {
		fmt.Fprintf(os.Stderr, "error: --pct must be between 0 and 100\n")
		os.Exit(1)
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
		logger.Warn("signal received, stopping after current operation")
		cancel()
	}()

	if err := s.Migrate(ctx); err != nil {
		logger.Error("failed to migrate schema", slog.Any("error", err))
		os.Exit(1)
	}

	if err := s.SetTrafficPercentage(ctx, *trafficPct); err != nil {
		logger.Error("failed to set traffic percentage", slog.Any("error", err))
		os.Exit(1)
	}

	logger.Info("traffic percentage set", slog.Int("pct", *trafficPct), slog.String("phase", "4"))
	fmt.Printf("traffic percentage set to %d%% for v2 traffic\n", *trafficPct)
	fmt.Println("traffic finished")
}

func newLogger(format string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}
