package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/example/liveshift/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store holds the pgx connection pool.
type Store struct {
	db *pgxpool.Pool
}

// NewStore creates a new connection pool.
func NewStore(dsn string) (*Store, error) {
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	// Verify connection
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return &Store{db: pool}, nil
}

// NewWorkerStore creates a connection pool tuned for the migration worker:
// fewer connections and lock/statement timeouts so the worker cannot starve
// or block the v1 API (see design doc locks-deadlocks-transaccion).
func NewWorkerStore(dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}
	cfg.MaxConns = 4
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET lock_timeout = '2s'; SET statement_timeout = '30s'")
		return err
	}

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}
	return &Store{db: pool}, nil
}

// ResetTestData removes all rows from v1, v2, outbox and checkpoint tables.
// Intended for tests/CI only.
func (s *Store) ResetTestData(ctx context.Context) error {
	stmts := []string{
		"TRUNCATE v2_reactions, v2_members, v2_messages, v2_channels RESTART IDENTITY CASCADE",
		"TRUNCATE reactions, members, messages, channels RESTART IDENTITY CASCADE",
		"TRUNCATE outbox RESTART IDENTITY CASCADE",
		"TRUNCATE backfill_checkpoints",
		"TRUNCATE traffic_config",
		"TRUNCATE reconcile_checkpoints",
		"TRUNCATE migration_state",
	}
	for _, st := range stmts {
		if _, err := s.db.Exec(ctx, st); err != nil {
			return fmt.Errorf("failed to reset test data: %w", err)
		}
	}
	return nil
}

// Close closes the connection pool.
func (s *Store) Close() error {
	if s.db != nil {
		s.db.Close()
	}
	return nil
}

// Migrate runs the schema initialization SQL.
func (s *Store) Migrate(ctx context.Context) error {
	schema := `
	CREATE TABLE IF NOT EXISTS channels (
		channel_id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		name TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS members (
		id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		channel_id INTEGER NOT NULL REFERENCES channels(channel_id),
		user_id INTEGER NOT NULL,
		role TEXT NOT NULL DEFAULT 'member'
	);

	CREATE TABLE IF NOT EXISTS messages (
		id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		channel_id INTEGER NOT NULL REFERENCES channels(channel_id),
		author_id INTEGER NOT NULL,
		content TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS reactions (
		id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		message_id INTEGER NOT NULL REFERENCES messages(id),
		user_id INTEGER NOT NULL,
		emoji VARCHAR(10) NOT NULL
	);

	CREATE TABLE IF NOT EXISTS outbox (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		operation TEXT NOT NULL,
		payload TEXT NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		processed_at TIMESTAMPTZ,
		UNIQUE (operation, payload)
	);

	CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox (created_at) WHERE processed_at IS NULL;

	CREATE TABLE IF NOT EXISTS migration_state (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		phase TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		UNIQUE (phase)
	);

	CREATE INDEX IF NOT EXISTS migration_state_phase_idx ON migration_state (phase);

	CREATE TABLE IF NOT EXISTS backfill_checkpoints (
		table_name TEXT PRIMARY KEY,
		last_id BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS traffic_config (
		key TEXT PRIMARY KEY,
		value INT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS reconcile_checkpoints (
		table_name TEXT PRIMARY KEY,
		last_id BIGINT NOT NULL DEFAULT 0,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS v2_channels (
		channel_id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS v2_members (
		id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		channel_id INTEGER NOT NULL REFERENCES v2_channels(channel_id),
		user_id INTEGER NOT NULL,
		role TEXT NOT NULL DEFAULT 'member',
		UNIQUE (channel_id, user_id)
	);

	CREATE TABLE IF NOT EXISTS v2_messages (
		id INTEGER PRIMARY KEY,
		channel_id INTEGER NOT NULL REFERENCES v2_channels(channel_id),
		author_id INTEGER NOT NULL,
		content TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS v2_reactions (
		id INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
		message_id INTEGER NOT NULL REFERENCES v2_messages(id),
		user_id INTEGER NOT NULL,
		emoji VARCHAR(10) NOT NULL,
		UNIQUE (message_id, user_id, emoji)
	);
	`

	_, err := s.db.Exec(ctx, schema)
	if err != nil {
		return fmt.Errorf("failed to migrate schema: %w", err)
	}

	slog.Info("schema migrated", slog.String("schema", "v1"))
	return nil
}

// GetMigrationState returns the current status of a migration phase.
func (s *Store) GetMigrationState(ctx context.Context, phase string) (string, error) {
	var status string
	err := s.db.QueryRow(ctx,
		"SELECT status FROM migration_state WHERE phase = $1", phase).Scan(&status)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "pending", nil
		}
		return "", fmt.Errorf("failed to get migration state: %w", err)
	}
	return status, nil
}

// SetMigrationState updates the status of a migration phase.
func (s *Store) SetMigrationState(ctx context.Context, phase, status string) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO migration_state (phase, status, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (phase) DO UPDATE SET status = $2, updated_at = NOW()`,
		phase, status)
	if err != nil {
		return fmt.Errorf("failed to set migration state: %w", err)
	}
	return nil
}

// GetBackfillCheckpoint returns the last processed id for a backfilled table.
// Returns 0 when no checkpoint exists yet.
func (s *Store) GetBackfillCheckpoint(ctx context.Context, tableName string) (int, error) {
	var lastID int
	err := s.db.QueryRow(ctx,
		"SELECT last_id FROM backfill_checkpoints WHERE table_name = $1", tableName).Scan(&lastID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to get backfill checkpoint: %w", err)
	}
	return lastID, nil
}

// SetBackfillCheckpoint persists the last processed id for a backfilled table.
func (s *Store) SetBackfillCheckpoint(ctx context.Context, tableName string, lastID int) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO backfill_checkpoints (table_name, last_id, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (table_name) DO UPDATE SET last_id = $2, updated_at = NOW()`,
		tableName, lastID)
	if err != nil {
		return fmt.Errorf("failed to set backfill checkpoint: %w", err)
	}
	return nil
}

// GetReconcileCheckpoint returns the last processed id for a reconciled table.
// Returns 0 when no checkpoint exists yet.
// Returns 0 when no checkpoint exists yet.
func (s *Store) GetReconcileCheckpoint(ctx context.Context, tableName string) (int, error) {
	var lastID int
	err := s.db.QueryRow(ctx,
		"SELECT last_id FROM reconcile_checkpoints WHERE table_name = $1", tableName).Scan(&lastID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to get reconcile checkpoint: %w", err)
	}
	return lastID, nil
}

// GetTrafficPercentage returns the current traffic percentage routed to v2.
// Returns 0 when no config exists yet.
func (s *Store) GetTrafficPercentage(ctx context.Context) (int, error) {
	var pct int
	err := s.db.QueryRow(ctx,
		"SELECT value FROM traffic_config WHERE key = 'percentage'").Scan(&pct)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to get traffic percentage: %w", err)
	}
	return pct, nil
}

// SetTrafficPercentage persists the traffic percentage routed to v2.
func (s *Store) SetTrafficPercentage(ctx context.Context, pct int) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO traffic_config (key, value, updated_at)
		 VALUES ('percentage', $1, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = $1, updated_at = NOW()`,
		pct)
	if err != nil {
		return fmt.Errorf("failed to set traffic percentage: %w", err)
	}
	return nil
}

// SetReconcileCheckpoint persists the last processed id for a reconciled table.
func (s *Store) SetReconcileCheckpoint(ctx context.Context, tableName string, lastID int) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO reconcile_checkpoints (table_name, last_id, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (table_name) DO UPDATE SET last_id = $2, updated_at = NOW()`,
		tableName, lastID)
	if err != nil {
		return fmt.Errorf("failed to set reconcile checkpoint: %w", err)
	}
	return nil
}

// CountPendingOutbox returns the number of unprocessed outbox entries.
func (s *Store) CountPendingOutbox(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRow(ctx,
		"SELECT COUNT(*) FROM outbox WHERE processed_at IS NULL").Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count pending outbox: %w", err)
	}
	return count, nil
}

// IsGateOpen checks if the migration gate is open (pending=0 for 24h).
func (s *Store) IsGateOpen(ctx context.Context) (bool, error) {
	count, err := s.CountPendingOutbox(ctx)
	if err != nil {
		return false, err
	}
	if count != 0 {
		return false, nil
	}

	var lastProcessedAt *time.Time
	err = s.db.QueryRow(ctx,
		"SELECT MAX(processed_at) FROM outbox").Scan(&lastProcessedAt)
	if err != nil {
		return false, fmt.Errorf("failed to check last processed: %w", err)
	}
	return IsGateSatisfied(count, lastProcessedAt, time.Now()), nil
}

// ProcessOutboxBatch processes a batch of pending outbox entries using SKIP LOCKED.
// It writes to v2 and marks entries as processed. Returns count processed.
func (s *Store) ProcessOutboxBatch(ctx context.Context, batchSize int) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`SELECT id, operation, payload FROM outbox
		 WHERE processed_at IS NULL
		 ORDER BY created_at
		 LIMIT $1
		 FOR UPDATE SKIP LOCKED`, batchSize)
	if err != nil {
		return 0, fmt.Errorf("failed to query pending outbox: %w", err)
	}
	defer rows.Close()

	type outboxEntry struct {
		id        string
		operation string
		payload   string
	}
	var entries []outboxEntry
	for rows.Next() {
		var e outboxEntry
		if err := rows.Scan(&e.id, &e.operation, &e.payload); err != nil {
			return 0, fmt.Errorf("failed to scan outbox entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("failed to iterate outbox: %w", err)
	}
	rows.Close()

	processed := 0
	for _, e := range entries {
		// Write to v2 based on operation type
		switch e.operation {
		case OpCreateChannel:
			// Look up v1 channel by name, then write to v2
			var channelID int
			var createdAt time.Time
			err = tx.QueryRow(ctx,
				"SELECT channel_id, created_at FROM channels WHERE name = $1", e.payload).Scan(&channelID, &createdAt)
			if err != nil {
				return 0, fmt.Errorf("failed to lookup v1 channel: %w", err)
			}
			_, err = tx.Exec(ctx,
				"INSERT INTO v2_channels (channel_id, name, created_at) VALUES ($1, $2, $3) ON CONFLICT (channel_id) DO NOTHING",
				channelID, e.payload, createdAt)
			if err != nil {
				return 0, fmt.Errorf("failed to write v2 channel: %w", err)
			}

		case OpJoinChannel:
			// payload = channelID:userID:role
			var channelID, userID int
			var role string
			var parseErr error
			channelID, userID, role, parseErr = ParseJoinChannelPayload(e.payload)
			if parseErr != nil {
				return 0, parseErr
			}
			_, err = tx.Exec(ctx,
				"INSERT INTO v2_members (channel_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT (channel_id, user_id) DO NOTHING",
				channelID, userID, role)
			if err != nil {
				return 0, fmt.Errorf("failed to write v2 member: %w", err)
			}

		case OpPostMessage:
			// payload = channelID:authorID:content
			var channelID, authorID int
			var content string
			var parseErr error
			channelID, authorID, content, parseErr = ParsePostMessagePayload(e.payload)
			if parseErr != nil {
				return 0, parseErr
			}
			// Look up v1 message by channel, author, content
			var msgID int
			var createdAt time.Time
			err = tx.QueryRow(ctx,
				"SELECT id, created_at FROM messages WHERE channel_id = $1 AND author_id = $2 AND content = $3", channelID, authorID, content).Scan(&msgID, &createdAt)
			if err != nil {
				return 0, fmt.Errorf("failed to lookup v1 message: %w", err)
			}
			_, err = tx.Exec(ctx,
				"INSERT INTO v2_messages (id, channel_id, author_id, content, created_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO NOTHING",
				msgID, channelID, authorID, content, createdAt)
			if err != nil {
				return 0, fmt.Errorf("failed to write v2 message: %w", err)
			}

		case OpAddReaction:
			// payload = messageID:userID:emoji
			var messageID, userID int
			var emoji string
			var parseErr error
			messageID, userID, emoji, parseErr = ParseAddReactionPayload(e.payload)
			if parseErr != nil {
				return 0, parseErr
			}
			_, err = tx.Exec(ctx,
				"INSERT INTO v2_reactions (message_id, user_id, emoji) VALUES ($1, $2, $3) ON CONFLICT (message_id, user_id, emoji) DO NOTHING",
				messageID, userID, emoji)
			if err != nil {
				return 0, fmt.Errorf("failed to write v2 reaction: %w", err)
			}
		}

		// Mark as processed
		_, err = tx.Exec(ctx,
			"UPDATE outbox SET processed_at = NOW() WHERE id = $1", e.id)
		if err != nil {
			return 0, fmt.Errorf("failed to mark outbox processed: %w", err)
		}
		processed++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit tx: %w", err)
	}
	return processed, nil
}

// backfillBatchFunc processes one batch for a table and returns the new cursor,
// the number of rows processed and any error.
type backfillBatchFunc func(ctx context.Context, lastID int, batchSize int) (int, int, error)

// backfillTable runs the standard checkpointed batch loop for a single table.
func (s *Store) backfillTable(ctx context.Context, tableName string, batchSize int, batch backfillBatchFunc) (int, error) {
	total := 0
	lastID, err := s.GetBackfillCheckpoint(ctx, tableName)
	if err != nil {
		return total, err
	}
	for {
		newLastID, count, err := batch(ctx, lastID, batchSize)
		if err != nil {
			return total, err
		}
		if count == 0 {
			break
		}
		lastID = newLastID
		if err := s.SetBackfillCheckpoint(ctx, tableName, lastID); err != nil {
			return total, err
		}
		total += count
		if count < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond) // throttle
	}
	return total, nil
}

// BackfillV1ToV2 copies all existing v1 data to v2 in batches.
// Checkpoints (last processed id per table) are persisted in backfill_checkpoints
// so an interrupted run can resume without re-scanning from the start.
func (s *Store) BackfillV1ToV2(ctx context.Context, batchSize int) (int, error) {
	total := 0

	// Channels (cursor by channel_id).
	n, err := s.backfillTable(ctx, "channels", batchSize, func(ctx context.Context, lastID int, batchSize int) (int, int, error) {
		rows, err := s.db.Query(ctx,
			"SELECT channel_id, name, created_at FROM channels WHERE channel_id > $1 ORDER BY channel_id LIMIT $2",
			lastID, batchSize)
		if err != nil {
			return lastID, 0, fmt.Errorf("failed to query v1 channels: %w", err)
		}
		defer rows.Close()
		count := 0
		newLastID := lastID
		for rows.Next() {
			var id int
			var name string
			var createdAt time.Time
			if err := rows.Scan(&id, &name, &createdAt); err != nil {
				return lastID, count, fmt.Errorf("failed to scan v1 channel: %w", err)
			}
			if _, err := s.db.Exec(ctx,
				"INSERT INTO v2_channels (channel_id, name, created_at) VALUES ($1, $2, $3) ON CONFLICT (channel_id) DO NOTHING",
				id, name, createdAt); err != nil {
				return lastID, count, fmt.Errorf("failed to backfill channel: %w", err)
			}
			newLastID = id
			count++
		}
		if err := rows.Err(); err != nil {
			return lastID, count, fmt.Errorf("failed to iterate v1 channels: %w", err)
		}
		return newLastID, count, nil
	})
	if err != nil {
		return total, err
	}
	total += n

	// Messages (cursor by id).
	n, err = s.backfillTable(ctx, "messages", batchSize, func(ctx context.Context, lastID int, batchSize int) (int, int, error) {
		rows, err := s.db.Query(ctx,
			"SELECT id, channel_id, author_id, content, created_at FROM messages WHERE id > $1 ORDER BY id LIMIT $2",
			lastID, batchSize)
		if err != nil {
			return lastID, 0, fmt.Errorf("failed to query v1 messages: %w", err)
		}
		defer rows.Close()
		count := 0
		newLastID := lastID
		for rows.Next() {
			var id, channelID, authorID int
			var content string
			var createdAt time.Time
			if err := rows.Scan(&id, &channelID, &authorID, &content, &createdAt); err != nil {
				return lastID, count, fmt.Errorf("failed to scan v1 message: %w", err)
			}
			if _, err := s.db.Exec(ctx,
				"INSERT INTO v2_messages (id, channel_id, author_id, content, created_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO NOTHING",
				id, channelID, authorID, content, createdAt); err != nil {
				return lastID, count, fmt.Errorf("failed to backfill message: %w", err)
			}
			newLastID = id
			count++
		}
		if err := rows.Err(); err != nil {
			return lastID, count, fmt.Errorf("failed to iterate v1 messages: %w", err)
		}
		return newLastID, count, nil
	})
	if err != nil {
		return total, err
	}
	total += n

	// Members (cursor by id).
	n, err = s.backfillTable(ctx, "members", batchSize, func(ctx context.Context, lastID int, batchSize int) (int, int, error) {
		rows, err := s.db.Query(ctx,
			"SELECT id, channel_id, user_id, role FROM members WHERE id > $1 ORDER BY id LIMIT $2",
			lastID, batchSize)
		if err != nil {
			return lastID, 0, fmt.Errorf("failed to query v1 members: %w", err)
		}
		defer rows.Close()
		count := 0
		newLastID := lastID
		for rows.Next() {
			var id, channelID, userID int
			var role string
			if err := rows.Scan(&id, &channelID, &userID, &role); err != nil {
				return lastID, count, fmt.Errorf("failed to scan v1 member: %w", err)
			}
			if _, err := s.db.Exec(ctx,
				"INSERT INTO v2_members (channel_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT (channel_id, user_id) DO NOTHING",
				channelID, userID, role); err != nil {
				return lastID, count, fmt.Errorf("failed to backfill member: %w", err)
			}
			newLastID = id
			count++
		}
		if err := rows.Err(); err != nil {
			return lastID, count, fmt.Errorf("failed to iterate v1 members: %w", err)
		}
		return newLastID, count, nil
	})
	if err != nil {
		return total, err
	}
	total += n

	// Reactions (cursor by id).
	n, err = s.backfillTable(ctx, "reactions", batchSize, func(ctx context.Context, lastID int, batchSize int) (int, int, error) {
		rows, err := s.db.Query(ctx,
			"SELECT id, message_id, user_id, emoji FROM reactions WHERE id > $1 ORDER BY id LIMIT $2",
			lastID, batchSize)
		if err != nil {
			return lastID, 0, fmt.Errorf("failed to query v1 reactions: %w", err)
		}
		defer rows.Close()
		count := 0
		newLastID := lastID
		for rows.Next() {
			var id, messageID, userID int
			var emoji string
			if err := rows.Scan(&id, &messageID, &userID, &emoji); err != nil {
				return lastID, count, fmt.Errorf("failed to scan v1 reaction: %w", err)
			}
			if _, err := s.db.Exec(ctx,
				"INSERT INTO v2_reactions (message_id, user_id, emoji) VALUES ($1, $2, $3) ON CONFLICT (message_id, user_id, emoji) DO NOTHING",
				messageID, userID, emoji); err != nil {
				return lastID, count, fmt.Errorf("failed to backfill reaction: %w", err)
			}
			newLastID = id
			count++
		}
		if err := rows.Err(); err != nil {
			return lastID, count, fmt.Errorf("failed to iterate v1 reactions: %w", err)
		}
		return newLastID, count, nil
	})
	if err != nil {
		return total, err
	}
	total += n

	return total, nil
}

// ReconcileDiff holds the result of reconciling one table.
// It is exported for use by callers such as cmd/reconcile.
type ReconcileDiff struct {
	Table   string
	V1Count int
	V2Count int
	Missing int
	Extra   int
}

// ReconcileV1V2 compares v1 and v2 data table by table.
// It reports counts, missing rows (in v1 but not v2) and extra rows (in v2 but not v1).
// It never modifies data. Checkpoints are persisted so an interrupted run resumes.
func (s *Store) ReconcileV1V2(ctx context.Context, batchSize int) ([]ReconcileDiff, error) {
	type tableSpec struct {
		name   string
		idCol  string
		v2Name string
	}
	tables := []tableSpec{
		{"channels", "channel_id", "v2_channels"},
		{"messages", "id", "v2_messages"},
		{"members", "id", "v2_members"},
		{"reactions", "id", "v2_reactions"},
	}

	var diffs []ReconcileDiff
	for _, t := range tables {
		var v1Count, v2Count int
		if err := s.db.QueryRow(ctx,
			fmt.Sprintf("SELECT COUNT(*) FROM %s", t.name)).Scan(&v1Count); err != nil {
			return diffs, fmt.Errorf("failed to count %s: %w", t.name, err)
		}
		if err := s.db.QueryRow(ctx,
			fmt.Sprintf("SELECT COUNT(*) FROM %s", t.v2Name)).Scan(&v2Count); err != nil {
			return diffs, fmt.Errorf("failed to count %s: %w", t.v2Name, err)
		}

		diff := ReconcileDiff{Table: t.name, V1Count: v1Count, V2Count: v2Count}

		// Missing in v2 (present in v1).
		missing, err := s.reconcileMissing(ctx, t.name, t.idCol, t.v2Name, batchSize)
		if err != nil {
			return diffs, err
		}
		diff.Missing = missing

		// Extra in v2 (not in v1).
		extra, err := s.reconcileExtra(ctx, t.v2Name, t.idCol, t.name, batchSize)
		if err != nil {
			return diffs, err
		}
		diff.Extra = extra

		diffs = append(diffs, diff)
	}
	return diffs, nil
}

// reconcileDiff counts ids present in sourceTable but absent from targetTable.
// checkpointName controls the persisted resume cursor. Uses a batched ANY(
// check instead of one query per id to avoid N+1 queries.
func (s *Store) reconcileDiff(ctx context.Context, sourceTable, targetTable, idCol, checkpointName string, batchSize int) (int, error) {
	total := 0
	lastID, err := s.GetReconcileCheckpoint(ctx, checkpointName)
	if err != nil {
		return 0, err
	}
	for {
		rows, err := s.db.Query(ctx,
			fmt.Sprintf("SELECT %s FROM %s WHERE %s > $1 ORDER BY %s LIMIT $2", idCol, sourceTable, idCol, idCol),
			lastID, batchSize)
		if err != nil {
			return total, fmt.Errorf("failed to query %s: %w", sourceTable, err)
		}
		var ids []int
		newLastID := lastID
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to scan %s: %w", sourceTable, err)
			}
			ids = append(ids, id)
			newLastID = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return total, fmt.Errorf("failed to iterate %s: %w", sourceTable, err)
		}
		if len(ids) == 0 {
			break
		}

		// Batch existence check in target table.
		existing := make(map[int]struct{}, len(ids))
		qrows, err := s.db.Query(ctx,
			fmt.Sprintf("SELECT %s FROM %s WHERE %s = ANY($1)", idCol, targetTable, idCol), ids)
		if err != nil {
			return total, fmt.Errorf("failed to check %s: %w", targetTable, err)
		}
		for qrows.Next() {
			var id int
			if err := qrows.Scan(&id); err != nil {
				qrows.Close()
				return total, fmt.Errorf("failed to scan %s: %w", targetTable, err)
			}
			existing[id] = struct{}{}
		}
		qrows.Close()
		if err := qrows.Err(); err != nil {
			return total, fmt.Errorf("failed to iterate %s: %w", targetTable, err)
		}

		for _, id := range ids {
			if _, ok := existing[id]; !ok {
				total++
			}
		}

		lastID = newLastID
		if err := s.SetReconcileCheckpoint(ctx, checkpointName, lastID); err != nil {
			return total, err
		}
		if len(ids) < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return total, nil
}

// reconcileMissing counts v1 ids that do not exist in v2.
func (s *Store) reconcileMissing(ctx context.Context, v1Table, idCol, v2Table string, batchSize int) (int, error) {
	return s.reconcileDiff(ctx, v1Table, v2Table, idCol, v1Table, batchSize)
}

// reconcileExtra counts v2 ids that do not exist in v1.
func (s *Store) reconcileExtra(ctx context.Context, v2Table, idCol, v1Table string, batchSize int) (int, error) {
	return s.reconcileDiff(ctx, v2Table, v1Table, idCol, v2Table+"_extra", batchSize)
}

// CompleteMigration sets the migration state to completed if gate is open.
func (s *Store) CompleteMigration(ctx context.Context) error {
	open, err := s.IsGateOpen(ctx)
	if err != nil {
		return fmt.Errorf("failed to check gate: %w", err)
	}
	if !open {
		return fmt.Errorf("migration gate is not open: pending outbox entries or less than 24h")
	}
	return s.SetMigrationState(ctx, "fase_1", "completed")
}

// CreateChannel creates a new channel with Outbox + idempotencia.
func (s *Store) CreateChannel(ctx context.Context, name string) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var outboxID string
	err = tx.QueryRow(ctx,
		`INSERT INTO outbox (operation, payload) VALUES ($1, $2)
		 ON CONFLICT (operation, payload) DO NOTHING
		 		RETURNING id`, OpCreateChannel, CreateChannelPayload(name)).Scan(&outboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// already processed (idempotent): conflict on (operation, payload)
			return 0, nil
		}
		return 0, fmt.Errorf("failed to upsert outbox: %w", err)
	}
	_ = outboxID

	var id int
	err = tx.QueryRow(ctx,
		"INSERT INTO channels (name, created_at) VALUES ($1, NOW()) RETURNING channel_id",
		name).Scan(&id)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit tx: %w", err)
	}
	return id, nil
}

// JoinChannel adds a member to a channel with Outbox + idempotencia.
func (s *Store) JoinChannel(ctx context.Context, channelID, userID int, role string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var outboxID string
	payload := JoinChannelPayload(channelID, userID, role)
	err = tx.QueryRow(ctx,
		`INSERT INTO outbox (operation, payload) VALUES ($1, $2)
		 ON CONFLICT (operation, payload) DO NOTHING
		 RETURNING id`, OpJoinChannel, payload).Scan(&outboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// already processed (idempotent): conflict on (operation, payload)
			return nil
		}
		return fmt.Errorf("failed to upsert outbox: %w", err)
	}

	_, err = tx.Exec(ctx,
		"INSERT INTO members (channel_id, user_id, role) VALUES ($1, $2, $3)",
		channelID, userID, role)
	if err != nil {
		return fmt.Errorf("failed to insert member: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit tx: %w", err)
	}
	return nil
}

// PostMessage creates a new message in a channel with Outbox + idempotencia.
func (s *Store) PostMessage(ctx context.Context, channelID, authorID int, content string) (int, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	payload := PostMessagePayload(channelID, authorID, content)
	var outboxID string
	err = tx.QueryRow(ctx,
		`INSERT INTO outbox (operation, payload) VALUES ($1, $2)
		 ON CONFLICT (operation, payload) DO NOTHING
		 RETURNING id`, OpPostMessage, payload).Scan(&outboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// already processed (idempotent): conflict on (operation, payload)
			return 0, nil
		}
		return 0, fmt.Errorf("failed to upsert outbox: %w", err)
	}

	var id int
	err = tx.QueryRow(ctx,
		"INSERT INTO messages (channel_id, author_id, content) VALUES ($1, $2, $3) RETURNING id",
		channelID, authorID, content).Scan(&id)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit tx: %w", err)
	}
	return id, nil
}

// AddReaction adds a reaction to a message with Outbox + idempotencia.
func (s *Store) AddReaction(ctx context.Context, messageID, userID int, emoji string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	payload := AddReactionPayload(messageID, userID, emoji)
	var outboxID string
	err = tx.QueryRow(ctx,
		`INSERT INTO outbox (operation, payload) VALUES ($1, $2)
		 ON CONFLICT (operation, payload) DO NOTHING
		 RETURNING id`, OpAddReaction, payload).Scan(&outboxID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// already processed (idempotent): conflict on (operation, payload)
			return nil
		}
		return fmt.Errorf("failed to upsert outbox: %w", err)
	}

	_, err = tx.Exec(ctx,
		"INSERT INTO reactions (message_id, user_id, emoji) VALUES ($1, $2, $3)",
		messageID, userID, emoji)
	if err != nil {
		return fmt.Errorf("failed to insert reaction: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit tx: %w", err)
	}
	return nil
}

// GetMessagesByChannel lists messages from a channel with pagination.
func (s *Store) GetMessagesByChannel(ctx context.Context, channelID, limit int, beforeCreatedAt time.Time) ([]domain.Message, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, channel_id, author_id, content, created_at FROM messages WHERE channel_id = $1 AND created_at < $2 ORDER BY created_at DESC LIMIT $3",
		channelID, beforeCreatedAt, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []domain.Message
	for rows.Next() {
		var m domain.Message
		var content sql.NullString // contenido nullable
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.AuthorID, &content, &m.CreatedAt); err != nil {
			return nil, err
		}
		if content.Valid {
			m.Content = content.String
		}
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

// GetMessagesByChannelV2 lists messages from v2 for a channel with pagination.
func (s *Store) GetMessagesByChannelV2(ctx context.Context, channelID, limit int, beforeCreatedAt time.Time) ([]domain.Message, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, channel_id, author_id, content, created_at FROM v2_messages WHERE channel_id = $1 AND created_at < $2 ORDER BY created_at DESC LIMIT $3",
		channelID, beforeCreatedAt, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var messages []domain.Message
	for rows.Next() {
		var m domain.Message
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.AuthorID, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

// GetReactionsByMessage returns all reactions for a message.
func (s *Store) GetReactionsByMessage(ctx context.Context, messageID int) ([]domain.Reaction, error) {
	rows, err := s.db.Query(ctx,
		"SELECT id, message_id, user_id, emoji FROM reactions WHERE message_id = $1",
		messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var reactions []domain.Reaction
	for rows.Next() {
		var r domain.Reaction
		if err := rows.Scan(&r.ID, &r.MessageID, &r.UserID, &r.Emoji); err != nil {
			return nil, err
		}
		reactions = append(reactions, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return reactions, nil
}

// Preflight verifies the target schema matches the expected contract.
// It introspects information_schema (tables, columns, types, nullability, FKs)
// and validates schema_migrations version.
func (s *Store) Preflight(ctx context.Context, expectedVersion string) error {
	// 1. Verify schema_migrations exists and version applied matches expected.
	var appliedVersion string
	err := s.db.QueryRow(ctx,
		"SELECT version FROM schema_migrations WHERE version = $1",
		expectedVersion).Scan(&appliedVersion)
	if err != nil {
		return fmt.Errorf("schema migration version %s not applied: %w", expectedVersion, err)
	}

	// 2. Introspect tables in public schema.
	expectedTables := map[string]bool{
		"channels":         true,
		"members":          true,
		"messages":         true,
		"reactions":        true,
		"message_contents": true,
	}

	rows, err := s.db.Query(ctx,
		`SELECT table_name FROM information_schema.tables
		 WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`)
	if err != nil {
		return fmt.Errorf("failed to introspect tables: %w", err)
	}
	defer rows.Close()

	foundTables := map[string]bool{}
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err != nil {
			return fmt.Errorf("failed to scan table name: %w", err)
		}
		foundTables[tableName] = true
	}

	for table := range expectedTables {
		if !foundTables[table] {
			return fmt.Errorf("missing expected table: %s", table)
		}
	}

	// 3. Introspect columns for each expected table and check nullability.
	expectedColumns := map[string]map[string]struct {
		udtName   string
		udtSchema string
		nullable  bool
	}{
		"channels": {
			"channel_id": {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"name":       {udtName: "text", udtSchema: "pg_catalog", nullable: false},
			"created_at": {udtName: "timestamptz", udtSchema: "pg_catalog", nullable: false},
		},
		"members": {
			"id":         {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"channel_id": {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"user_id":    {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"role":       {udtName: "text", udtSchema: "pg_catalog", nullable: false},
		},
		"messages": {
			"id":                 {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"channel_id":         {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"author_id":          {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"message_content_id": {udtName: "uuid", udtSchema: "pg_catalog", nullable: true},
			"reaction_count":     {udtName: "int4", udtSchema: "pg_catalog", nullable: false},
			"created_at":         {udtName: "timestamptz", udtSchema: "pg_catalog", nullable: false},
		},
		"reactions": {
			"id":         {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"message_id": {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"user_id":    {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"emoji":      {udtName: "reaction_emoji", udtSchema: "public", nullable: false},
		},
		"message_contents": {
			"id":      {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"content": {udtName: "text", udtSchema: "pg_catalog", nullable: false},
		},
	}

	colRows, err := s.db.Query(ctx,
		`SELECT table_name, column_name, udt_name, udt_schema, is_nullable
		 FROM information_schema.columns
		 WHERE table_schema = 'public'
		 ORDER BY table_name, ordinal_position`)
	if err != nil {
		return fmt.Errorf("failed to introspect columns: %w", err)
	}
	defer colRows.Close()

	columnSpecs := map[string]map[string]struct {
		udtName   string
		udtSchema string
		nullable  bool
	}{}
	for colRows.Next() {
		var tableName, columnName, udtName, udtSchema, isNullable string
		if err := colRows.Scan(&tableName, &columnName, &udtName, &udtSchema, &isNullable); err != nil {
			return fmt.Errorf("failed to scan column info: %w", err)
		}
		if columnSpecs[tableName] == nil {
			columnSpecs[tableName] = map[string]struct {
				udtName   string
				udtSchema string
				nullable  bool
			}{}
		}
		columnSpecs[tableName][columnName] = struct {
			udtName   string
			udtSchema string
			nullable  bool
		}{
			udtName:   udtName,
			udtSchema: udtSchema,
			nullable:  isNullable == "YES",
		}
	}

	for table, columns := range expectedColumns {
		actual, ok := columnSpecs[table]
		if !ok {
			return fmt.Errorf("table %s not found in information_schema", table)
		}
		for column, expected := range columns {
			actualCol, ok := actual[column]
			if !ok {
				return fmt.Errorf("missing column %s.%s", table, column)
			}
			if actualCol.udtName != expected.udtName || actualCol.udtSchema != expected.udtSchema {
				return fmt.Errorf("column %s.%s: expected type %s.%s, got %s.%s",
					table, column, expected.udtSchema, expected.udtName,
					actualCol.udtSchema, actualCol.udtName)
			}
			if actualCol.nullable != expected.nullable {
				return fmt.Errorf("column %s.%s: expected nullable=%v, got %v",
					table, column, expected.nullable, actualCol.nullable)
			}
		}
	}

	slog.Info("schema preflight passed", slog.String("version", expectedVersion))
	return nil
}
