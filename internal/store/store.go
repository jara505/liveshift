package store

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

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

// Close closes the connection pool.
func (s *Store) Close() error {
	if s.db != nil {
		s.db.Close()
	}
	return nil
}

// Migrate runs the schema initialization SQL.
// Intentional dolor: sin versionado, SQL init simple una sola vez.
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
	`

	_, err := s.db.Exec(ctx, schema)
	if err != nil {
		return fmt.Errorf("failed to migrate schema: %w", err)
	}

	log.Println("Schema migrated (v1 doloroso)")
	return nil
}

// CreateChannel creates a new channel.
func (s *Store) CreateChannel(ctx context.Context, name string) (int, error) {
	var id int
	err := s.db.QueryRow(ctx,
		"INSERT INTO channels (name, created_at) VALUES ($1, NOW()) RETURNING channel_id",
		name).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// JoinChannel adds a member to a channel.
func (s *Store) JoinChannel(ctx context.Context, channelID, userID int, role string) error {
	_, err := s.db.Exec(ctx,
		"INSERT INTO members (channel_id, user_id, role) VALUES ($1, $2, $3)",
		channelID, userID, role)
	return err
}

// PostMessage creates a new message in a channel.
func (s *Store) PostMessage(ctx context.Context, channelID, authorID int, content string) (int, error) {
	var id int
	err := s.db.QueryRow(ctx,
		"INSERT INTO messages (channel_id, author_id, content) VALUES ($1, $2, $3) RETURNING id",
		channelID, authorID, content).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

// AddReaction adds a reaction to a message.
func (s *Store) AddReaction(ctx context.Context, messageID, userID int, emoji string) error {
	_, err := s.db.Exec(ctx,
		"INSERT INTO reactions (message_id, user_id, emoji) VALUES ($1, $2, $3)",
		messageID, userID, emoji)
	return err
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
	return reactions, nil
}