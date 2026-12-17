-- +goose Up
-- Agent tools: a user's remote MCP servers (streamable HTTP) and uploaded
-- skills, and which of them (plus the built-in tools) each bot may use. A bot
-- without capability rows has no tools, so existing bots keep replying as before.

CREATE TABLE mcp_servers (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    url            TEXT NOT NULL,
    -- AES-GCM sealed JSON object of request headers; the names stay readable.
    headers_sealed BYTEA,
    header_names   JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled        BOOLEAN NOT NULL DEFAULT TRUE,
    tools_cache    JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_error     TEXT,
    checked_at     BIGINT,
    created_at     BIGINT NOT NULL,
    updated_at     BIGINT NOT NULL,
    UNIQUE (user_id, name)
);

CREATE TABLE skills (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL,
    body        TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    version     INTEGER NOT NULL DEFAULT 1,
    created_at  BIGINT NOT NULL,
    updated_at  BIGINT NOT NULL,
    UNIQUE (user_id, name)
);

CREATE TABLE skill_files (
    skill_id UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    path     TEXT NOT NULL,
    content  TEXT NOT NULL,
    size     INTEGER NOT NULL,
    PRIMARY KEY (skill_id, path)
);

CREATE TABLE bot_capabilities (
    bot_id     UUID NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('builtin', 'mcp', 'skill')),
    ref        TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (bot_id, kind, ref)
);

-- +goose Down
DROP TABLE bot_capabilities;
DROP TABLE skill_files;
DROP TABLE skills;
DROP TABLE mcp_servers;
