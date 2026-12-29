-- 002_v2_target.sql
-- Schema v2 (clean architecture target)
--
-- Order: apply 001_v1_initial.sql first on a fresh database, then this file.
-- On an existing v1 database, this file must NOT be applied blindly: IF NOT EXISTS
-- preserves the v1 integer columns while the final INSERT records version 002,
-- leaving a mismatched schema that Preflight will reject.
-- For a fresh v2-only target, this file is self-sufficient (creates schema_migrations).

CREATE TABLE IF NOT EXISTS schema_migrations (
    version VARCHAR(255) PRIMARY KEY,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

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
