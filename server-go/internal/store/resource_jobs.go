package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// CreateWithJobs inserts a resource and its derivative jobs in one transaction.
// Either both exist or neither does; a worker can never see a resource with a
// half-written task set.
func (s *ResourceStore) CreateWithJobs(
	ctx context.Context,
	resource domain.Resource,
	jobTypes []string,
	runAfter, now int64,
) (domain.Resource, error) {
	metadata, err := json.Marshal(resource.Metadata)
	if err != nil {
		return domain.Resource{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Resource{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	stored, err := scanResourceRow(tx.QueryRow(ctx,
		`INSERT INTO resources
			(id, memo_id, user_id, filename, resource_type, mime_type, file_size,
			 storage_type, storage_path, metadata, ai_description, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		 RETURNING `+resourceReturningColumns,
		resource.ID, resource.MemoID, resource.UserID, resource.Filename, resource.Type,
		resource.MimeType, resource.FileSize, resource.StorageType, resource.StoragePath,
		metadata, resource.AiDescription, resource.CreatedAt, resource.UpdatedAt))
	if err != nil {
		return domain.Resource{}, err
	}
	for _, jobType := range jobTypes {
		if _, err := tx.Exec(ctx,
			`INSERT INTO resource_jobs
				(resource_id, job_type, status, attempts, max_attempts, next_run_at,
				 last_error, created_at, updated_at)
			 VALUES ($1, $2, 'pending', 0, 5, $3, NULL, $4, $4)
			 ON CONFLICT (resource_id, job_type) DO NOTHING`,
			resource.ID, jobType, runAfter, now); err != nil {
			return domain.Resource{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Resource{}, err
	}
	return stored, nil
}

// EnqueueJobs makes sure each derivative type has a pending job. The primary
// key collapses duplicate enqueues; a completed entry is reopened so a missing
// derivative can be regenerated.
func (s *ResourceStore) EnqueueJobs(
	ctx context.Context,
	resourceID uuid.UUID,
	jobTypes []string,
	runAfter, now int64,
) error {
	for _, jobType := range jobTypes {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO resource_jobs
				(resource_id, job_type, status, attempts, max_attempts, next_run_at,
				 last_error, created_at, updated_at)
			 VALUES ($1, $2, 'pending', 0, 5, $3, NULL, $4, $4)
			 ON CONFLICT (resource_id, job_type) DO UPDATE SET
				status = 'pending',
				next_run_at = LEAST(resource_jobs.next_run_at, EXCLUDED.next_run_at),
				last_error = NULL,
				updated_at = EXCLUDED.updated_at`,
			resourceID, jobType, runAfter, now); err != nil {
			return err
		}
	}
	return nil
}

// ClaimDueJobs atomically claims due work. FOR UPDATE SKIP LOCKED gives
// concurrent workers disjoint batches. Stale running jobs are reclaimed after
// ten minutes so a crashed process cannot strand a derivative forever.
func (s *ResourceStore) ClaimDueJobs(
	ctx context.Context,
	now, staleBefore int64,
	limit int,
) ([]domain.ResourceJob, error) {
	rows, err := s.pool.Query(ctx,
		`WITH due AS (
		     SELECT resource_id, job_type
		     FROM resource_jobs
		     WHERE (status = 'pending' AND next_run_at <= $1)
		        OR (status = 'running' AND updated_at < $3)
		     ORDER BY next_run_at ASC
		     LIMIT $2
		     FOR UPDATE SKIP LOCKED
		 )
		 UPDATE resource_jobs AS jobs
		 SET status = 'running', updated_at = $1, last_error = NULL
		 FROM due
		 WHERE jobs.resource_id = due.resource_id AND jobs.job_type = due.job_type
		 RETURNING jobs.resource_id, jobs.job_type, jobs.attempts, jobs.max_attempts`,
		now, limit, staleBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := []domain.ResourceJob{}
	for rows.Next() {
		var job domain.ResourceJob
		if err := rows.Scan(&job.ResourceID, &job.JobType, &job.Attempts, &job.MaxAttempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (s *ResourceStore) CompleteJob(
	ctx context.Context,
	resourceID uuid.UUID,
	jobType string,
	now int64,
) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE resource_jobs
		 SET status = 'completed', last_error = NULL, updated_at = $3
		 WHERE resource_id = $1 AND job_type = $2`,
		resourceID, jobType, now)
	return err
}

func (s *ResourceStore) FailJob(
	ctx context.Context,
	resourceID uuid.UUID,
	jobType, lastError string,
	runAfter, now int64,
) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE resource_jobs
		 SET attempts = attempts + 1,
		     status = CASE WHEN attempts + 1 >= max_attempts THEN 'failed' ELSE 'pending' END,
		     last_error = $3,
		     next_run_at = $4,
		     updated_at = $5
		 WHERE resource_id = $1 AND job_type = $2 AND status = 'running'`,
		resourceID, jobType, lastError, runAfter, now)
	return err
}

// ByID loads a resource for the worker, independent of the requesting user.
func (s *ResourceStore) ByID(ctx context.Context, resourceID uuid.UUID) (domain.Resource, error) {
	return scanResourceRow(s.pool.QueryRow(ctx,
		`SELECT `+resourceSelectColumns+` FROM resources r WHERE r.id = $1`, resourceID))
}

// MergeMetadata applies a JSON patch without clobbering fields written by a
// concurrent derivative job.
func (s *ResourceStore) MergeMetadata(
	ctx context.Context,
	resourceID uuid.UUID,
	patch map[string]any,
) error {
	encoded, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE resources
		 SET metadata = COALESCE(metadata, '{}'::jsonb) || $2::jsonb
		 WHERE id = $1`,
		resourceID, encoded)
	return err
}
