-- 002_v2_target.sql
-- Schema v2 (clean architecture target)

CREATE TYPE reaction_emoji AS ENUM ('👍', '👎', '❤️', '😂', '🎉', '🔥');

CREATE TABLE IF NOT EXISTS message_contents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    content TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channels (
    channel_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id UUID NOT NULL REFERENCES channels(channel_id),
    user_id UUID NOT NULL,
    role TEXT NOT NULL DEFAULT 'member'
);

CREATE TABLE IF NOT EXISTS messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel_id UUID NOT NULL REFERENCES channels(channel_id),
    author_id UUID NOT NULL,
    message_content_id UUID REFERENCES message_contents(id),
    reaction_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS reactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    message_id UUID NOT NULL REFERENCES messages(id),
    user_id UUID NOT NULL,
    emoji reaction_emoji NOT NULL
);

INSERT INTO schema_migrations (version) VALUES ('002') ON CONFLICT (version) DO NOTHING;
