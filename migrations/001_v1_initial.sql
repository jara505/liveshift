-- 001_v1_initial.sql
-- Schema v1 (initial doloroso) - extracted from store.go Migrate()

CREATE TABLE IF NOT EXISTS schema_migrations (
    version VARCHAR(255) PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO schema_migrations (version) VALUES ('001') ON CONFLICT (version) DO NOTHING;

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
