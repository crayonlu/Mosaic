-- +goose Up
CREATE TABLE IF NOT EXISTS resource_jobs (
    resource_id UUID NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
    job_type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5,
    next_run_at BIGINT NOT NULL,
    last_error TEXT,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (resource_id, job_type)
);

CREATE INDEX IF NOT EXISTS idx_resource_jobs_due
    ON resource_jobs (status, next_run_at);
