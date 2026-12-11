package domain

import (
	"strings"

	"github.com/google/uuid"
)

// Resource derivative work is persisted before any processor runs. Keeping the
// types here lets the store, service, and worker share one vocabulary.
const (
	ResourceJobImageThumb       = "image_thumb"
	ResourceJobImageOptimized   = "image_optimized"
	ResourceJobVideoThumb       = "video_thumb"
	ResourceJobVideoOptimized   = "video_optimized"
	ResourceJobImageDescription = "image_description"
)

// ResourceJob is one durable derivative unit of work for a resource.
type ResourceJob struct {
	ResourceID  uuid.UUID
	JobType     string
	Attempts    int32
	MaxAttempts int32
}

// ResourceJobTypesForMime returns the derivative jobs a fresh upload needs.
// Image descriptions are queued for images; the worker skips them when the
// configured provider lacks vision support.
func ResourceJobTypesForMime(mimeType string) []string {
	if strings.HasPrefix(mimeType, "video/") {
		return []string{ResourceJobVideoThumb, ResourceJobVideoOptimized}
	}
	if strings.HasPrefix(mimeType, "image/") {
		return []string{
			ResourceJobImageThumb,
			ResourceJobImageOptimized,
			ResourceJobImageDescription,
		}
	}
	return nil
}
