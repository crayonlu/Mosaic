-- +goose Up
-- Normalize legacy second-based business timestamps to Unix epoch milliseconds.
-- JWT exp/iat remain Unix seconds by protocol convention; date-only columns are
-- untouched. The predicates make the migration idempotent for already-ms rows.
UPDATE users SET created_at = created_at * 1000
WHERE created_at > 0 AND created_at < 100000000000;
UPDATE users SET updated_at = updated_at * 1000
WHERE updated_at > 0 AND updated_at < 100000000000;

UPDATE user_ai_configs SET created_at = created_at * 1000
WHERE created_at > 0 AND created_at < 100000000000;
UPDATE user_ai_configs SET updated_at = updated_at * 1000
WHERE updated_at > 0 AND updated_at < 100000000000;

UPDATE app_settings SET updated_at = updated_at * 1000
WHERE updated_at > 0 AND updated_at < 100000000000;

UPDATE server_ai_configs SET updated_at = updated_at * 1000
WHERE updated_at > 0 AND updated_at < 100000000000;
