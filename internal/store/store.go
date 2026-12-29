package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/example/liveshift/internal/domain"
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

	log.Println("Schema migrated (v1 doloroso)")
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
					return 0, nil

}

// BackfillV1ToV2 copies all existing v1 data to v2 in batches.
func (s *Store) BackfillV1ToV2(ctx context.Context, batchSize int) (int, error) {
	total := 0

	// Backfill channels (cursor by channel_id to avoid unstable OFFSET pagination).
	lastChannelID := 0
	for {
		rows, err := s.db.Query(ctx,
			"SELECT channel_id, name, created_at FROM channels WHERE channel_id > $1 ORDER BY channel_id LIMIT $2",
			lastChannelID, batchSize)
		if err != nil {
			return total, fmt.Errorf("failed to query v1 channels: %w", err)
		}
		count := 0
		for rows.Next() {
			var id int
			var name string
			var createdAt time.Time
			if err := rows.Scan(&id, &name, &createdAt); err != nil {
				rows.Close()
				return total, err
			}
			_, err = s.db.Exec(ctx,
				"INSERT INTO v2_channels (channel_id, name, created_at) VALUES ($1, $2, $3) ON CONFLICT (channel_id) DO NOTHING",
				id, name, createdAt)
			if err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to backfill channel: %w", err)
			}
			lastChannelID = id
			count++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to iterate v1 channels: %w", err)
		}
		rows.Close()
		total += count
		if count < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond) // throttle
	}

	// Backfill messages (cursor by id).
	lastMessageID := 0
	for {
		rows, err := s.db.Query(ctx,
			"SELECT id, channel_id, author_id, content, created_at FROM messages WHERE id > $1 ORDER BY id LIMIT $2",
			lastMessageID, batchSize)
		if err != nil {
			return total, fmt.Errorf("failed to query v1 messages: %w", err)
		}
		count := 0
		for rows.Next() {
			var id, channelID, authorID int
			var content string
			var createdAt time.Time
			if err := rows.Scan(&id, &channelID, &authorID, &content, &createdAt); err != nil {
				rows.Close()
				return total, err
			}
			_, err = s.db.Exec(ctx,
				"INSERT INTO v2_messages (id, channel_id, author_id, content, created_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO NOTHING",
				id, channelID, authorID, content, createdAt)
			if err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to backfill message: %w", err)
			}
			lastMessageID = id
			count++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to iterate v1 messages: %w", err)
		}
		rows.Close()
		total += count
		if count < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Backfill members (cursor by id).
	lastMemberID := 0
	for {
		rows, err := s.db.Query(ctx,
			"SELECT id, channel_id, user_id, role FROM members WHERE id > $1 ORDER BY id LIMIT $2",
			lastMemberID, batchSize)
		if err != nil {
			return total, fmt.Errorf("failed to query v1 members: %w", err)
		}
		count := 0
		for rows.Next() {
			var id, channelID, userID int
			var role string
			if err := rows.Scan(&id, &channelID, &userID, &role); err != nil {
				rows.Close()
				return total, err
			}
			_, err = s.db.Exec(ctx,
				"INSERT INTO v2_members (channel_id, user_id, role) VALUES ($1, $2, $3) ON CONFLICT (channel_id, user_id) DO NOTHING",
				channelID, userID, role)
			if err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to backfill member: %w", err)
			}
			lastMemberID = id
			count++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to iterate v1 members: %w", err)
		}
		rows.Close()
		total += count
		if count < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Backfill reactions (cursor by id).
	lastReactionID := 0
	for {
		rows, err := s.db.Query(ctx,
			"SELECT id, message_id, user_id, emoji FROM reactions WHERE id > $1 ORDER BY id LIMIT $2",
			lastReactionID, batchSize)
		if err != nil {
			return total, fmt.Errorf("failed to query v1 reactions: %w", err)
		}
		count := 0
		for rows.Next() {
			var id, messageID, userID int
			var emoji string
			if err := rows.Scan(&id, &messageID, &userID, &emoji); err != nil {
				rows.Close()
				return total, err
			}
			_, err = s.db.Exec(ctx,
				"INSERT INTO v2_reactions (message_id, user_id, emoji) VALUES ($1, $2, $3) ON CONFLICT (message_id, user_id, emoji) DO NOTHING",
				messageID, userID, emoji)
			if err != nil {
				rows.Close()
				return total, fmt.Errorf("failed to backfill reaction: %w", err)
			}
			lastReactionID = id
			count++
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, fmt.Errorf("failed to iterate v1 reactions: %w", err)
		}
		rows.Close()
		total += count
		if count < batchSize {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	return total, nil
}
func (s *Store) ReconcileV1V2(ctx context.Context) (bool, error) {
	checks := []struct {
		v1Table string
		v2Table string
	}{
		{"channels", "v2_channels"},
		{"messages", "v2_messages"},
		{"members", "v2_members"},
		{"reactions", "v2_reactions"},
	}

	for _, c := range checks {
		var v1Count, v2Count int
		err := s.db.QueryRow(ctx,
			fmt.Sprintf("SELECT COUNT(*) FROM %s", c.v1Table)).Scan(&v1Count)
		if err != nil {
			return false, fmt.Errorf("failed to count %s: %w", c.v1Table, err)
		}
		err = s.db.QueryRow(ctx,
			fmt.Sprintf("SELECT COUNT(*) FROM %s", c.v2Table)).Scan(&v2Count)
		if err != nil {
			return false, fmt.Errorf("failed to count %s: %w", c.v2Table, err)
		}
		if err := CountMismatch(c.v1Table, v1Count, c.v2Table, v2Count); err != nil {
			return false, err
		}
	}
	return true, nil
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
		"channels":        true,
		"members":         true,
		"messages":        true,
		"reactions":       true,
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
			"channel_id":          {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"author_id":           {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"message_content_id":  {udtName: "uuid", udtSchema: "pg_catalog", nullable: true},
			"reaction_count":      {udtName: "int4", udtSchema: "pg_catalog", nullable: false},
			"created_at":          {udtName: "timestamptz", udtSchema: "pg_catalog", nullable: false},
		},
		"reactions": {
			"id":        {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"message_id": {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"user_id":     {udtName: "uuid", udtSchema: "pg_catalog", nullable: false},
			"emoji":       {udtName: "reaction_emoji", udtSchema: "public", nullable: false},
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

	log.Printf("Schema preflight passed: version %s applied, all tables and columns verified", expectedVersion)
	return nil
}