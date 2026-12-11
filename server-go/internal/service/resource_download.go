package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// DownloadVariant returns the requested rendition, falling back to the original
// when a derivative has not been produced.
func (s *ResourceService) DownloadVariant(
	ctx context.Context,
	userID string,
	resourceID uuid.UUID,
	variant string,
) (*Download, error) {
	resource, err := s.lookup(ctx, userID, resourceID)
	if err != nil {
		return nil, err
	}
	owner, ok := storageOwner(resource.StoragePath)
	if !ok {
		return nil, domain.ResourceNotFound()
	}

	switch variant {
	case "thumb":
		path, mime := thumbnailPathFor(resource, owner)
		if s.blobs.Exists(ctx, path) {
			return s.getBlob(ctx, path, mime)
		}
		s.enqueueMissing(ctx, resource.ID, []string{thumbnailJobFor(resource)})
	case "opt":
		path, mime := optimizedPath(owner, resourceID, resource.MimeType)
		if s.blobs.Exists(ctx, path) {
			return s.getBlob(ctx, path, mime)
		}
		s.enqueueMissing(ctx, resource.ID, []string{optimizedJobFor(resource)})
	}
	return s.getBlob(ctx, resource.StoragePath, resource.MimeType)
}

// DownloadThumbnail returns a resource thumbnail, falling back to the original
// bytes when no derivative was ever recorded.
func (s *ResourceService) DownloadThumbnail(
	ctx context.Context,
	userID string,
	resourceID uuid.UUID,
) (*Download, error) {
	resource, err := s.lookup(ctx, userID, resourceID)
	if err != nil {
		return nil, err
	}
	if owner, ok := storageOwner(resource.StoragePath); ok {
		path, mime := thumbnailPathFor(resource, owner)
		if s.blobs.Exists(ctx, path) {
			return s.getBlob(ctx, path, mime)
		}
		s.enqueueMissing(ctx, resource.ID, []string{thumbnailJobFor(resource)})
	}
	return s.getBlob(ctx, resource.StoragePath, resource.MimeType)
}

func thumbnailPathFor(resource domain.Resource, owner string) (string, string) {
	if strings.HasPrefix(resource.MimeType, "video/") {
		if path, ok := domain.ThumbnailStoragePath(resource.Metadata); ok {
			if mime, ok := domain.ThumbnailMimeType(resource.Metadata); ok {
				return path, mime
			}
			return path, thumbnailMIMEType
		}
		return videoThumbnailPath(owner, resource.ID), thumbnailMIMEType
	}
	return imageThumbnailPath(owner, resource.ID), thumbnailMIMEType
}

func thumbnailJobFor(resource domain.Resource) string {
	if strings.HasPrefix(resource.MimeType, "video/") {
		return domain.ResourceJobVideoThumb
	}
	return domain.ResourceJobImageThumb
}

func optimizedJobFor(resource domain.Resource) string {
	if strings.HasPrefix(resource.MimeType, "video/") {
		return domain.ResourceJobVideoOptimized
	}
	return domain.ResourceJobImageOptimized
}

func (s *ResourceService) enqueueMissing(ctx context.Context, resourceID uuid.UUID, jobTypes []string) {
	if s.jobs == nil {
		return
	}
	now := time.Now().UnixMilli()
	if err := s.jobs.EnqueueJobs(ctx, resourceID, jobTypes, now, now); err != nil {
		slog.WarnContext(ctx, "enqueueing a missing resource derivative",
			"resourceId", resourceID, "err", err)
	}
}

func (s *ResourceService) lookup(ctx context.Context, userID string, resourceID uuid.UUID) (domain.Resource, error) {
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return domain.Resource{}, domain.InvalidUUID(err)
	}
	resource, err := s.store.ByIDForUser(ctx, userUUID, resourceID, true)
	if errors.Is(err, domain.ErrNoRows) {
		return domain.Resource{}, domain.ResourceNotFound()
	}
	if err != nil {
		return domain.Resource{}, move(err)
	}
	return resource, nil
}

func (s *ResourceService) getBlob(ctx context.Context, path, mimeType string) (*Download, error) {
	data, err := s.blobs.Get(ctx, path)
	if err != nil {
		return nil, move(err)
	}
	return &Download{Data: data, MimeType: mimeType}, nil
}
