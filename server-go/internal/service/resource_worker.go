package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const (
	ResourceJobBatchSize  = 10
	ResourceSweepInterval = 2 * time.Second
	resourceJobBaseDelay  = 5 * time.Second
	resourceJobStaleAfter = 10 * time.Minute
)

// ProcessDueJobs claims one batch of durable derivative jobs and runs them.
// Failures are recorded with backoff; a job never disappears silently.
func (s *ResourceService) ProcessDueJobs(ctx context.Context) (int, error) {
	if s.jobs == nil {
		return 0, nil
	}
	now := time.Now().UnixMilli()
	jobs, err := s.jobs.ClaimDueJobs(
		ctx,
		now,
		now-int64(resourceJobStaleAfter/time.Millisecond),
		ResourceJobBatchSize,
	)
	if err != nil {
		return 0, domain.Internal(err)
	}
	for _, job := range jobs {
		if runErr := s.runResourceJob(ctx, job); runErr != nil {
			attempts := job.Attempts + 1
			delay := resourceJobBackoff(attempts)
			retryAt := time.Now().UnixMilli() + int64(delay/time.Millisecond)
			slog.WarnContext(ctx, "resource derivative job failed",
				"resourceId", job.ResourceID, "jobType", job.JobType,
				"attempt", attempts, "err", runErr)
			if failErr := s.jobs.FailJob(
				ctx, job.ResourceID, job.JobType,
				truncateError(errorDetail(runErr)), retryAt, time.Now().UnixMilli(),
			); failErr != nil {
				return len(jobs), domain.Internal(failErr)
			}
			continue
		}
		if err := s.jobs.CompleteJob(ctx, job.ResourceID, job.JobType, time.Now().UnixMilli()); err != nil {
			return len(jobs), domain.Internal(err)
		}
	}
	return len(jobs), nil
}

func resourceJobBackoff(attempts int32) time.Duration {
	shift := attempts - 1
	if shift < 0 {
		shift = 0
	}
	if shift > 5 {
		shift = 5
	}
	return resourceJobBaseDelay * time.Duration(1<<uint(shift))
}

func (s *ResourceService) runResourceJob(ctx context.Context, job domain.ResourceJob) error {
	resource, err := s.store.ByID(ctx, job.ResourceID)
	if errors.Is(err, domain.ErrNoRows) {
		return nil
	}
	if err != nil {
		return domain.Internal(err)
	}
	if resource.IsDeleted {
		return nil
	}
	owner, ok := storageOwner(resource.StoragePath)
	if !ok {
		return domain.Internal(fmt.Errorf("resource %s has no storage owner", resource.ID))
	}
	data, err := s.blobs.Get(ctx, resource.StoragePath)
	if err != nil {
		return move(err)
	}

	switch job.JobType {
	case domain.ResourceJobImageThumb:
		thumbnail, err := s.images.CreateThumbnail(data)
		if err != nil {
			return domain.Internal(err)
		}
		return s.putDerivative(ctx, imageThumbnailPath(owner, resource.ID), thumbnail, thumbnailMIMEType)
	case domain.ResourceJobImageOptimized:
		optimized, err := s.images.CreateOptimized(data)
		if err != nil {
			return domain.Internal(err)
		}
		return s.putDerivative(ctx, optimizedImagePath(owner, resource.ID), optimized, optimizedImageMIME)
	case domain.ResourceJobVideoThumb:
		thumbnail, err := s.videos.CreateThumbnail(ctx, data)
		if err != nil {
			return domain.Internal(err)
		}
		path := videoThumbnailPath(owner, resource.ID)
		if err := s.putDerivative(ctx, path, thumbnail, thumbnailMIMEType); err != nil {
			return err
		}
		return s.store.MergeMetadata(ctx, resource.ID, map[string]any{
			domain.ThumbnailStoragePathKey: path,
			domain.ThumbnailMimeTypeKey:    thumbnailMIMEType,
		})
	case domain.ResourceJobVideoOptimized:
		optimized, err := s.videos.CreateOptimized(ctx, data)
		if err != nil {
			return domain.Internal(err)
		}
		return s.putDerivative(ctx, optimizedVideoPath(owner, resource.ID), optimized, optimizedVideoMIME)
	case domain.ResourceJobImageDescription:
		return s.processImageDescription(ctx, resource, data)
	default:
		return domain.Internal(fmt.Errorf("unknown resource job type %q", job.JobType))
	}
}

func (s *ResourceService) processImageDescription(
	ctx context.Context,
	resource domain.Resource,
	data []byte,
) error {
	if s.configs == nil || s.completions == nil {
		return nil
	}
	config, err := s.configs.ChatConfig(ctx, resource.UserID)
	if err != nil {
		slog.WarnContext(ctx, "skipping image description: no usable AI configuration",
			"resourceId", resource.ID, "err", err)
		return nil
	}
	if !config.SupportsVision {
		return nil
	}
	description, err := s.generateImageDescription(ctx, config, resource.MimeType, data)
	if err != nil {
		return err
	}
	_, err = s.store.SetAIDescription(ctx, resource.ID, resource.UserID, description, time.Now().UnixMilli())
	return err
}

func (s *ResourceService) putDerivative(ctx context.Context, path string, data []byte, mimeType string) error {
	if _, err := s.blobs.Put(ctx, path, data, mimeType); err != nil {
		return move(err)
	}
	return nil
}
