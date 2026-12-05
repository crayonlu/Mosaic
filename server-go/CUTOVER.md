# Cutting over from the Rust server to the Go server

Both servers speak the same HTTP contract, read the same PostgreSQL schema, and
serve the same `storage/` layout, so the cutover is a container swap plus one
bookkeeping step. No schema change and no data migration are involved.

## Status

**The Go server is production**, deployed as `go-fixed-20261205` — the Go
implementation plus the image-only memo fix. Rust was run in production on
2026-12-05 for a few hours (`rust-parity-20261205e`) and then rolled back at the
operator's request; the rollback was a container swap, no schema change.

The parity audit run during that window compared both servers on two clones of
the production database: 45 endpoint and write-path checks, including image-only
memo creation, bot reply payloads, memory contexts, the heat map and resource
thumbnails. It found five real divergences, all fixed in `server/` and merged to
`main`:

- search embedded queries as zero vectors (`semanticEnabled` was always false)
- heat map returned only days with data instead of every day in the range
- resource thumbnails answered 404 when no generated thumbnail existed
- bot replies omitted `status`, `errorMessage` and `clientRequestId`
- `/api/memory/context` omitted `similarMemos` and `debug`; the per-memo
  contexts map defaulted to ten entries where Go returned the whole log

The Rust server stays a maintained implementation and a ready alternative: its
image is built, the database bookkeeping for it is already in place (see the
section below), and switching back is one container swap.

## What was verified before writing this

- The full endpoint contract: 78 endpoints, every one driven with four
  credential classes (312 requests, 0 violations).
- Real-PostgreSQL behaviour on a clone of production: zero migrations re-applied
  across repeated boots; memos, diaries, resources, bots, stats and sync all
  round-trip.
- The built image: boots, answers `/health`, serves the admin UI and its SPA
  fallback, carries ffmpeg, and applies zero migrations.
- A real-provider smoke test verified embeddings, tags, summaries, bot replies,
  hybrid search and web clipping. Configuration and database content are omitted.

## Preconditions

- The Go image is built and pushed. The CI workflow defaults to
  `server-go/Dockerfile`; pass `server: rust` to build the old image instead.
- **Pin the Rust image tag you are replacing**, e.g.
  `docker tag ghcr.io/.../mosaic-server:latest ghcr.io/.../mosaic-server:pre-go`
  and push it. That tag is the rollback.
- `JWT_SECRET`, `ADMIN_PASSWORD`, `POSTGRES_PASSWORD` and `STORAGE_TYPE` are
  already in the deployment's `.env`; the Go server reads the same names.

## Cutover

```bash
cd ~/mosaic

# 1. Stop the Rust server. It is the only writer during normal operation.
docker compose stop mosaic-server

# 2. Record the bookkeeping you are about to hand over.
docker exec mosaic-postgres psql -U mosaic_user -d mosaic -c \
  "SELECT count(*) AS applied FROM _sqlx_migrations WHERE success;"
# Expect 37. Note the number; it must not change afterwards.

# 3. Record the migration history into goose's table. Run this ONCE, while
#    nothing else is writing. It never executes migration SQL.
docker run --rm --network mosaic_default \
  -e DATABASE_URL="postgres://mosaic_user:${POSTGRES_PASSWORD}@postgres:5432/mosaic" \
  -e JWT_SECRET="$JWT_SECRET" -e ADMIN_PASSWORD="$ADMIN_PASSWORD" \
  --entrypoint baseline-sqlx ghcr.io/.../mosaic-server:latest
# Expect: appliedInPreviousServer=37 newlyRecorded=37

# 4. Start the Go server. It applies zero migrations.
docker compose up -d mosaic-server

# 5. Verify.
curl -s localhost:8080/health                      # {"status":"ok","version":...}
docker logs mosaic-server | grep -c '"msg":"migration applied"'   # must be 0
```

## Verification immediately after

- `/health` answers, and a login returns a token whose claims verify.
- `GET /api/memos?pageSize=5` returns the real backlog.
- `GET /api/memos/search?query=<a word you know is in a memo>` returns
  `semanticEnabled: true` and ranks that memo first.
- `GET /admin/` serves the admin UI.
- The mobile app syncs without a full re-download: send a `POST /api/sync/pull`
  with the cursors a client already holds and confirm it returns only changes.

## Rollback

The Rust migration files remain unchanged, so their SHA-384 checksums still
match `_sqlx_migrations`. The Go copies add goose directives. The extra
`goose_db_version` table is inert.

```bash
docker compose stop mosaic-server
docker tag ghcr.io/.../mosaic-server:pre-go ghcr.io/.../mosaic-server:latest
docker compose up -d mosaic-server
```

Data written by the Go server is ordinary rows in the same schema, so the Rust
server reads it without conversion. The one thing rollback does not undo is a
user's password if it was changed during the window — the hash format is the
same, so it stays valid either way.

## Differences worth watching after cutover

- **The AI diary sweeper runs every 60 seconds** and can write diary entries
  with no request involved. Watch the first few entries it produces.
- **Every memo write now fans out to the provider** (embedding, and where
  enabled auto-tag, auto-summary and bot replies). This matches the Rust
  server's behaviour, but the call volume is worth watching for rate limits.
- **Semantic search degrades honestly**: a very short query may be answered by
  the keyword leg alone. `semanticEnabled` reports whether an embedding was
  produced, not whether it was decisive.
- **`threadCount` and `latestReplyId` describe the `(memo, bot, revision)`
  thread**, not the node's own subtree — matching the Rust server.
- `/admin/static/index.html` answers 301 to the directory, which Go's file
  server does and browsers follow. `/admin/` and deep links serve the SPA
  directly.

## Returning to the Rust server (2026-12-05)

The reverse swap is the same container swap with one bookkeeping row, because
the last migration after the Go cutover (`20261022130000_add_bot_reply_idempotency`)
was recorded only in `goose_db_version`, not in `_sqlx_migrations`.

**That row is already in production** (inserted during the 2026-12-05 switch), so
a future move only needs the image pull, `IMAGE_TAG`, and the verification. The
full procedure is kept here for a fresh deployment.

```bash
cd ~/mosaic

# 1. Pin the running Go image as the rollback, by image id.
docker tag "$(docker inspect mosaic-server --format '{{.Image}}')" \
  ghcr.io/crayonlu/mosaic/mosaic-server:pre-rust-20261205

# 2. Record the one migration sqlx does not know about. Its checksum is the
#    sha384 of server/migrations/20261022130000_add_bot_reply_idempotency.sql,
#    already applied by goose, so nothing is executed.
docker exec -i mosaic-postgres psql -U mosaic_user -d mosaic <<'SQL'
INSERT INTO _sqlx_migrations (version, description, success, checksum, execution_time)
VALUES (20261022130000, 'add bot reply idempotency', true,
        decode('<sha384 of the file>', 'hex'), 0)
ON CONFLICT (version) DO NOTHING;
SQL

# 3. Swap, and pin the tag so a later `docker compose up -d` cannot drift.
IMAGE_TAG=rust-parity-20261205e docker compose up -d mosaic-server
printf '\nIMAGE_TAG=rust-parity-20261205e\n' >> .env
```

Verify: `/health` answers with the crate version, the boot log shows
`Database migrations completed` with no `Applying migration` lines, a memo with
only an attachment is accepted, and `GET /api/memos/search?query=…` returns
`semanticEnabled: true`.

Roll back with `IMAGE_TAG=pre-rust-20261205 docker compose up -d mosaic-server`.
The extra `_sqlx_migrations` row is inert for Go.

## Known gaps, unchanged by cutover

Semantic and hybrid search exist, but the _memory_ paths still fall back to
recency when a memo has no embedding. The current HTTP contract is documented in `docs/server-api.md` and in
`internal/httpapi/openapi.json`. The public `/openapi.json` endpoint is included
in the source update and requires a new image deployment. The admin UI continues
to use the shared build from `server/admin-ui/`.
