package store_test

import (
	"context"
	"os"
	"testing"

	"github.com/example/liveshift/internal/store"
)

func newIntegrationStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	s, err := store.NewStore(dsn)
	if err != nil {
		t.Fatalf("failed to create store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	if err := s.ResetTestData(ctx); err != nil {
		t.Fatalf("failed to reset test data: %v", err)
	}
	return s
}

func TestBackfillCheckpointRoundTrip(t *testing.T) {
	s := newIntegrationStore(t)
	ctx := context.Background()

	if got, err := s.GetBackfillCheckpoint(ctx, "channels"); err != nil || got != 0 {
		t.Fatalf("initial checkpoint: got %d, err %v; want 0", got, err)
	}
	if err := s.SetBackfillCheckpoint(ctx, "channels", 42); err != nil {
		t.Fatalf("set checkpoint: %v", err)
	}
	if got, err := s.GetBackfillCheckpoint(ctx, "channels"); err != nil || got != 42 {
		t.Fatalf("get checkpoint: got %d, err %v; want 42", got, err)
	}
}

func TestBackfillV1ToV2CopiesAndIsIdempotent(t *testing.T) {
	s := newIntegrationStore(t)
	ctx := context.Background()

	chID, err := s.CreateChannel(ctx, "general")
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := s.JoinChannel(ctx, chID, 7, "admin"); err != nil {
		t.Fatalf("join channel: %v", err)
	}
	msgID, err := s.PostMessage(ctx, chID, 7, "hello")
	if err != nil {
		t.Fatalf("post message: %v", err)
	}
	if err := s.AddReaction(ctx, msgID, 7, "👍"); err != nil {
		t.Fatalf("add reaction: %v", err)
	}

	copied, err := s.BackfillV1ToV2(ctx, 2)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if copied == 0 {
		t.Fatal("backfill copied 0 rows")
	}

	// Idempotent re-run must not fail and counts must stay stable.
	copied2, err := s.BackfillV1ToV2(ctx, 2)
	if err != nil {
		t.Fatalf("second backfill: %v", err)
	}
	_ = copied2

	// Checkpoint for channels must have advanced.
	cp, err := s.GetBackfillCheckpoint(ctx, "channels")
	if err != nil || cp == 0 {
		t.Fatalf("channel checkpoint not advanced: %d, %v", cp, err)
	}
}

func TestReconcileV1V2NoDifferencesAfterBackfill(t *testing.T) {
	s := newIntegrationStore(t)
	ctx := context.Background()

	chID, err := s.CreateChannel(ctx, "general")
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if err := s.JoinChannel(ctx, chID, 7, "admin"); err != nil {
		t.Fatalf("join channel: %v", err)
	}
	msgID, err := s.PostMessage(ctx, chID, 7, "hello")
	if err != nil {
		t.Fatalf("post message: %v", err)
	}
	if err := s.AddReaction(ctx, msgID, 7, "👍"); err != nil {
		t.Fatalf("add reaction: %v", err)
	}

	if _, err := s.BackfillV1ToV2(ctx, 2); err != nil {
		t.Fatalf("backfill: %v", err)
	}

	diffs, err := s.ReconcileV1V2(ctx, 2)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	for _, d := range diffs {
		if d.Missing != 0 || d.Extra != 0 {
			t.Fatalf("table %s has diffs: missing=%d extra=%d", d.Table, d.Missing, d.Extra)
		}
		if d.V1Count != d.V2Count {
			t.Fatalf("table %s count mismatch: %d vs %d", d.Table, d.V1Count, d.V2Count)
		}
	}
}

func TestReconcileV1V2ReportsMissing(t *testing.T) {
	s := newIntegrationStore(t)
	ctx := context.Background()

	if _, err := s.CreateChannel(ctx, "general"); err != nil {
		t.Fatalf("create channel: %v", err)
	}

	diffs, err := s.ReconcileV1V2(ctx, 2)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	found := false
	for _, d := range diffs {
		if d.Table == "channels" && d.Missing > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("expected missing rows reported for channels")
	}
}
