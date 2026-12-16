-- +goose Up
-- Streaming agent chat: conversations hold AI SDK UIMessages (parts as JSONB),
-- runs track one generation each, and run_events keep the emitted UI Message
-- Stream chunks so a client can resume. bot_replies stays read-only until the
-- legacy endpoints are removed; its rows are copied in below.

CREATE TABLE conversations (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    memo_id         UUID NOT NULL REFERENCES memos(id) ON DELETE CASCADE,
    bot_id          UUID NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    revision_number INTEGER,
    title           TEXT NOT NULL DEFAULT '',
    active_run_id   UUID,
    last_message_at BIGINT NOT NULL,
    created_at      BIGINT NOT NULL,
    updated_at      BIGINT NOT NULL
);

-- One conversation per (memo, bot, memo revision), matching the legacy thread key.
CREATE UNIQUE INDEX idx_conversations_thread_key
    ON conversations(memo_id, bot_id, (COALESCE(revision_number, -1)));
CREATE INDEX idx_conversations_user_recent ON conversations(user_id, last_message_at DESC);

CREATE TABLE messages (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id   UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role              TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    status            TEXT NOT NULL DEFAULT 'completed'
                      CHECK (status IN ('streaming', 'completed', 'interrupted', 'failed')),
    parts             JSONB NOT NULL DEFAULT '[]',
    metadata          JSONB NOT NULL DEFAULT '{}',
    parent_id         UUID REFERENCES messages(id) ON DELETE SET NULL,
    client_message_id UUID UNIQUE,
    legacy_reply_id   UUID,
    error_message     TEXT,
    created_at        BIGINT NOT NULL,
    updated_at        BIGINT NOT NULL
);

CREATE INDEX idx_messages_conversation_order ON messages(conversation_id, created_at, id);
-- Makes the legacy backfill idempotent: one user and one assistant message per reply.
CREATE UNIQUE INDEX idx_messages_legacy_reply
    ON messages(legacy_reply_id, role) WHERE legacy_reply_id IS NOT NULL;

CREATE TABLE runs (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id      UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    assistant_message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    river_job_id         BIGINT,
    trigger              TEXT NOT NULL CHECK (trigger IN ('user', 'auto', 'regenerate')),
    status               TEXT NOT NULL DEFAULT 'queued'
                         CHECK (status IN ('queued', 'running', 'succeeded', 'failed',
                                           'cancelled', 'interrupted')),
    model                TEXT NOT NULL DEFAULT '',
    usage                JSONB,
    error                JSONB,
    step_count           INTEGER NOT NULL DEFAULT 0,
    created_at           BIGINT NOT NULL,
    started_at           BIGINT,
    finished_at          BIGINT
);

-- At most one live run per conversation.
CREATE UNIQUE INDEX idx_runs_one_active
    ON runs(conversation_id) WHERE status IN ('queued', 'running');
CREATE INDEX idx_runs_recent ON runs(created_at DESC);

ALTER TABLE conversations
    ADD CONSTRAINT conversations_active_run_fk
    FOREIGN KEY (active_run_id) REFERENCES runs(id) ON DELETE SET NULL;

CREATE TABLE run_events (
    run_id     UUID NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    seq        BIGINT NOT NULL,
    part       JSONB NOT NULL,
    created_at BIGINT NOT NULL,
    PRIMARY KEY (run_id, seq)
);

CREATE INDEX idx_run_events_created_at ON run_events(created_at);

-- +goose StatementBegin
-- Copies legacy bot_replies into conversations/messages. Safe to call repeatedly.
-- Thread rules match service.canonicalReplies: per (memo, bot, revision) the
-- earliest root reply wins, and later duplicate roots are dropped with their
-- descendants. Assistant messages reuse the reply id so legacy endpoints keep
-- resolving old ids. A follow-up becomes a user message (question + image file
-- parts) stamped 1 ms before its assistant answer so the pair sorts in order.
CREATE OR REPLACE FUNCTION mosaic_backfill_bot_conversations() RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
    DROP TABLE IF EXISTS _bot_reply_kept;
    CREATE TEMP TABLE _bot_reply_kept ON COMMIT DROP AS
    WITH RECURSIVE ranked_roots AS (
        SELECT id,
               row_number() OVER (
                   PARTITION BY memo_id, bot_id, COALESCE(revision_number, -1)
                   ORDER BY created_at, id
               ) AS rn
        FROM bot_replies
        WHERE parent_reply_id IS NULL AND user_question IS NULL
    ),
    discarded AS (
        SELECT id FROM ranked_roots WHERE rn > 1
        UNION
        SELECT br.id FROM bot_replies br JOIN discarded d ON br.parent_reply_id = d.id
    )
    SELECT br.*, b.user_id
    FROM bot_replies br
    JOIN bots b ON b.id = br.bot_id
    WHERE NOT EXISTS (SELECT 1 FROM discarded d WHERE d.id = br.id);

    INSERT INTO conversations (
        user_id, memo_id, bot_id, revision_number, last_message_at, created_at, updated_at
    )
    SELECT user_id, memo_id, bot_id, revision_number,
           max(created_at), min(created_at), max(GREATEST(updated_at, created_at))
    FROM _bot_reply_kept
    GROUP BY user_id, memo_id, bot_id, revision_number
    ON CONFLICT DO NOTHING;

    INSERT INTO messages (
        id, conversation_id, role, status, parts, client_message_id, legacy_reply_id,
        created_at, updated_at
    )
    SELECT gen_random_uuid(), c.id, 'user', 'completed',
           jsonb_build_array(jsonb_build_object('type', 'text', 'text', k.user_question))
           || COALESCE((
               SELECT jsonb_agg(jsonb_build_object(
                          'type', 'file',
                          'mediaType', r.mime_type,
                          'filename', r.filename,
                          'url', '/api/resources/' || r.id || '/download'
                      ) ORDER BY rr.sort_order, rr.resource_id)
               FROM bot_reply_resources rr
               JOIN resources r ON r.id = rr.resource_id
               WHERE rr.reply_id = k.id
           ), '[]'::jsonb),
           k.client_request_id, k.id, k.created_at - 1, k.created_at - 1
    FROM _bot_reply_kept k
    JOIN conversations c
      ON c.memo_id = k.memo_id AND c.bot_id = k.bot_id
     AND c.revision_number IS NOT DISTINCT FROM k.revision_number
    WHERE k.user_question IS NOT NULL
    ON CONFLICT DO NOTHING;

    INSERT INTO messages (
        id, conversation_id, role, status, parts, error_message, legacy_reply_id,
        created_at, updated_at
    )
    SELECT k.id, c.id, 'assistant',
           CASE k.status
               WHEN 'pending' THEN 'interrupted'
               WHEN 'failed' THEN 'failed'
               ELSE 'completed'
           END,
           (CASE WHEN COALESCE(k.thinking_content, '') <> ''
                 THEN jsonb_build_array(jsonb_build_object(
                          'type', 'reasoning', 'text', k.thinking_content, 'state', 'done'))
                 ELSE '[]'::jsonb END)
           || (CASE WHEN k.content <> ''
                    THEN jsonb_build_array(jsonb_build_object(
                             'type', 'text', 'text', k.content, 'state', 'done'))
                    ELSE '[]'::jsonb END),
           k.error_message, k.id, k.created_at, GREATEST(k.updated_at, k.created_at)
    FROM _bot_reply_kept k
    JOIN conversations c
      ON c.memo_id = k.memo_id AND c.bot_id = k.bot_id
     AND c.revision_number IS NOT DISTINCT FROM k.revision_number
    ON CONFLICT DO NOTHING;
END;
$$;
-- +goose StatementEnd

SELECT mosaic_backfill_bot_conversations();
