package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/config"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

type jobTestStore struct {
	mu                  sync.Mutex
	resources           map[uuid.UUID]domain.Resource
	createdJobs         []string
	descriptions        map[uuid.UUID]string
	descriptionsApplied []bool
}

func newJobTestStore() *jobTestStore {
	return &jobTestStore{resources: map[uuid.UUID]domain.Resource{}, descriptions: map[uuid.UUID]string{}}
}

func (f *jobTestStore) MemoExists(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}
func (f *jobTestStore) Create(_ context.Context, resource domain.Resource) (domain.Resource, error) {
	return f.CreateWithJobs(context.Background(), resource, nil, 0, 0)
}
func (f *jobTestStore) CreateWithJobs(_ context.Context, resource domain.Resource, jobs []string, _, _ int64) (domain.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resources[resource.ID] = resource
	f.createdJobs = append(f.createdJobs, jobs...)
	return resource, nil
}
func (f *jobTestStore) ByID(_ context.Context, id uuid.UUID) (domain.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	resource, ok := f.resources[id]
	if !ok {
		return domain.Resource{}, domain.ErrNoRows
	}
	return resource, nil
}
func (f *jobTestStore) ByIDForUser(_ context.Context, _, id uuid.UUID, _ bool) (domain.Resource, error) {
	return f.ByID(context.Background(), id)
}
func (f *jobTestStore) ByIDForMemoOwner(_ context.Context, _, id uuid.UUID) (domain.Resource, error) {
	return f.ByID(context.Background(), id)
}
func (f *jobTestStore) SetAIDescription(_ context.Context, id, _ uuid.UUID, desc string, _ int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.descriptions[id]; exists {
		f.descriptionsApplied = append(f.descriptionsApplied, false)
		return false, nil
	}
	f.descriptions[id] = desc
	f.descriptionsApplied = append(f.descriptionsApplied, true)
	return true, nil
}
func (f *jobTestStore) List(context.Context, uuid.UUID, int64, int64) ([]domain.Resource, int64, error) {
	return nil, 0, nil
}
func (f *jobTestStore) UpdateMetadata(_ context.Context, id uuid.UUID, metadata map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	resource := f.resources[id]
	resource.Metadata = metadata
	f.resources[id] = resource
	return nil
}
func (f *jobTestStore) MergeMetadata(_ context.Context, id uuid.UUID, patch map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	resource := f.resources[id]
	if resource.Metadata == nil {
		resource.Metadata = map[string]any{}
	}
	for k, v := range patch {
		resource.Metadata[k] = v
	}
	f.resources[id] = resource
	return nil
}
func (f *jobTestStore) SoftDelete(context.Context, uuid.UUID, int64) error { return nil }

type jobTestJobs struct {
	due       []domain.ResourceJob
	completed []string
	failed    []string
	enqueued  []string
	failArgs  []string
}

func (f *jobTestJobs) EnqueueJobs(_ context.Context, _ uuid.UUID, types []string, _, _ int64) error {
	f.enqueued = append(f.enqueued, types...)
	return nil
}
func (f *jobTestJobs) ClaimDueJobs(context.Context, int64, int64, int) ([]domain.ResourceJob, error) {
	jobs := f.due
	f.due = nil
	return jobs, nil
}
func (f *jobTestJobs) CompleteJob(_ context.Context, _ uuid.UUID, jobType string, _ int64) error {
	f.completed = append(f.completed, jobType)
	return nil
}
func (f *jobTestJobs) FailJob(_ context.Context, _ uuid.UUID, jobType, message string, _, _ int64) error {
	f.failed = append(f.failed, jobType)
	f.failArgs = append(f.failArgs, message)
	return nil
}

type jobTestBlobs struct {
	mu      sync.Mutex
	objects map[string][]byte
	puts    []string
}

func newJobTestBlobs() *jobTestBlobs { return &jobTestBlobs{objects: map[string][]byte{}} }
func (f *jobTestBlobs) Put(_ context.Context, path string, data []byte, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[path] = append([]byte(nil), data...)
	f.puts = append(f.puts, path)
	return path, nil
}
func (f *jobTestBlobs) Get(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[path]
	if !ok {
		return nil, errors.New("missing blob")
	}
	return data, nil
}
func (f *jobTestBlobs) Delete(_ context.Context, path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, path)
	return nil
}
func (f *jobTestBlobs) Exists(_ context.Context, path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.objects[path]
	return ok
}
func (f *jobTestBlobs) PresignedGetURL(context.Context, string, time.Duration) (string, error) {
	return "url", nil
}
func (f *jobTestBlobs) PresignedPutURL(context.Context, string, time.Duration) (string, error) {
	return "url", nil
}

type jobTestImages struct{ thumbs, optimized int }

func (f *jobTestImages) CreateThumbnail([]byte) ([]byte, error) {
	f.thumbs++
	return []byte("thumb"), nil
}
func (f *jobTestImages) CreateOptimized([]byte) ([]byte, error) {
	f.optimized++
	return []byte("opt"), nil
}

type jobTestVideos struct{ thumbs, optimized int }

func (f *jobTestVideos) CreateThumbnail(context.Context, []byte) ([]byte, error) {
	f.thumbs++
	return []byte("vthumb"), nil
}
func (f *jobTestVideos) CreateOptimized(context.Context, []byte) ([]byte, error) {
	f.optimized++
	return []byte("vopt"), nil
}

type jobTestConfigs struct{ vision bool }

func (f jobTestConfigs) ChatConfig(context.Context, uuid.UUID) (domain.AIConfig, error) {
	return domain.AIConfig{SupportsVision: f.vision}, nil
}

type jobTestCompletions struct{ calls int }

func (f *jobTestCompletions) Complete(context.Context, CompletionRequest) (CompletionResult, error) {
	f.calls++
	return CompletionResult{Content: "A photo of a test scene."}, nil
}

func newJobTestService(store *jobTestStore, jobs *jobTestJobs, blobs *jobTestBlobs, images *jobTestImages, videos *jobTestVideos, configs jobTestConfigs, completions *jobTestCompletions) *ResourceService {
	return NewResourceService(store, blobs, images, videos, nil, config.StorageLocal, configs, completions).
		WithResourceJobs(jobs)
}

func TestResourceUploadSeedsJobsWithoutProcessing(t *testing.T) {
	store := newJobTestStore()
	jobs := &jobTestJobs{}
	blobs := newJobTestBlobs()
	images := &jobTestImages{}
	videos := &jobTestVideos{}
	completions := &jobTestCompletions{}
	service := newJobTestService(store, jobs, blobs, images, videos, jobTestConfigs{vision: true}, completions)

	if _, err := service.UploadResource(context.Background(), uuid.NewString(), CreateResourceRequest{
		Filename: "photo.jpg", MimeType: "image/jpeg", FileSize: 4, Metadata: map[string]any{"width": 100},
	}, []byte("image-bytes")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if len(store.createdJobs) != 3 || store.createdJobs[0] != domain.ResourceJobImageThumb ||
		store.createdJobs[2] != domain.ResourceJobImageDescription {
		t.Fatalf("created jobs = %v", store.createdJobs)
	}
	if images.thumbs != 0 || images.optimized != 0 || videos.thumbs != 0 || completions.calls != 0 {
		t.Fatalf("upload performed sync work: images=%d/%d videos=%d completions=%d",
			images.thumbs, images.optimized, videos.thumbs, completions.calls)
	}
}

func TestResourceWorkerProducesDerivatives(t *testing.T) {
	resourceID := uuid.New()
	userID := uuid.New()
	store := newJobTestStore()
	store.resources[resourceID] = domain.Resource{ID: resourceID, UserID: userID, MimeType: "image/jpeg", StoragePath: "resources/" + userID.String() + "/" + resourceID.String()}
	jobs := &jobTestJobs{due: []domain.ResourceJob{
		{ResourceID: resourceID, JobType: domain.ResourceJobImageThumb, MaxAttempts: 5},
		{ResourceID: resourceID, JobType: domain.ResourceJobImageOptimized, MaxAttempts: 5},
		{ResourceID: resourceID, JobType: domain.ResourceJobImageDescription, MaxAttempts: 5},
	}}
	blobs := newJobTestBlobs()
	blobs.objects[store.resources[resourceID].StoragePath] = []byte("image-bytes")
	images := &jobTestImages{}
	completions := &jobTestCompletions{}
	service := newJobTestService(store, jobs, blobs, images, &jobTestVideos{}, jobTestConfigs{vision: true}, completions)

	claimed, err := service.ProcessDueJobs(context.Background())
	if err != nil {
		t.Fatalf("worker: %v", err)
	}
	if claimed != 3 {
		t.Fatalf("claimed = %d, want 3", claimed)
	}
	if images.thumbs != 1 || images.optimized != 1 || completions.calls != 1 {
		t.Fatalf("deriver calls = %d/%d/%d", images.thumbs, images.optimized, completions.calls)
	}
	if len(jobs.completed) != 3 {
		t.Fatalf("completed = %v", jobs.completed)
	}
	if store.descriptions[resourceID] == "" {
		t.Fatal("description was not stored")
	}
}

func TestResourceWorkerRetriesFailures(t *testing.T) {
	resourceID := uuid.New()
	userID := uuid.New()
	store := newJobTestStore()
	store.resources[resourceID] = domain.Resource{ID: resourceID, UserID: userID, MimeType: "image/jpeg", StoragePath: "resources/" + userID.String() + "/" + resourceID.String()}
	jobs := &jobTestJobs{due: []domain.ResourceJob{{ResourceID: resourceID, JobType: domain.ResourceJobImageThumb, MaxAttempts: 5}}}
	blobs := newJobTestBlobs()
	blobs.objects[store.resources[resourceID].StoragePath] = []byte("image")
	images := &jobTestImages{}
	// Force a failure by removing the original between claim and processing.
	delete(blobs.objects, store.resources[resourceID].StoragePath)
	service := newJobTestService(store, jobs, blobs, images, &jobTestVideos{}, jobTestConfigs{}, &jobTestCompletions{})
	if _, err := service.ProcessDueJobs(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	if len(jobs.failed) != 1 || jobs.failed[0] != domain.ResourceJobImageThumb {
		t.Fatalf("failed = %v", jobs.failed)
	}
	if len(jobs.failArgs) != 1 || jobs.failArgs[0] == "" {
		t.Fatalf("missing failure detail: %v", jobs.failArgs)
	}
}

func TestResourceUploadSeedsVideoJobsWithoutProcessing(t *testing.T) {
	store := newJobTestStore()
	jobs := &jobTestJobs{}
	blobs := newJobTestBlobs()
	images := &jobTestImages{}
	videos := &jobTestVideos{}
	service := newJobTestService(store, jobs, blobs, images, videos, jobTestConfigs{}, &jobTestCompletions{})
	if _, err := service.UploadResource(context.Background(), uuid.NewString(), CreateResourceRequest{
		Filename: "clip.mp4", MimeType: "video/mp4", FileSize: 4,
	}, []byte("video-bytes")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if len(store.createdJobs) != 2 || store.createdJobs[0] != domain.ResourceJobVideoThumb ||
		store.createdJobs[1] != domain.ResourceJobVideoOptimized {
		t.Fatalf("video jobs = %v", store.createdJobs)
	}
	if images.thumbs != 0 || videos.thumbs != 0 || videos.optimized != 0 {
		t.Fatalf("video upload did sync work: %d/%d/%d", images.thumbs, videos.thumbs, videos.optimized)
	}
}

func TestResourceWorkerCreatesVideoThumbnailMetadata(t *testing.T) {
	resourceID := uuid.New()
	userID := uuid.New()
	store := newJobTestStore()
	store.resources[resourceID] = domain.Resource{ID: resourceID, UserID: userID, MimeType: "video/mp4", StoragePath: "resources/" + userID.String() + "/" + resourceID.String()}
	jobs := &jobTestJobs{due: []domain.ResourceJob{{ResourceID: resourceID, JobType: domain.ResourceJobVideoThumb, MaxAttempts: 5}}}
	blobs := newJobTestBlobs()
	blobs.objects[store.resources[resourceID].StoragePath] = []byte("video")
	videos := &jobTestVideos{}
	service := newJobTestService(store, jobs, blobs, &jobTestImages{}, videos, jobTestConfigs{}, &jobTestCompletions{})
	if _, err := service.ProcessDueJobs(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	if videos.thumbs != 1 {
		t.Fatalf("video thumb calls = %d", videos.thumbs)
	}
	path, ok := domain.ThumbnailStoragePath(store.resources[resourceID].Metadata)
	if !ok || !blobs.Exists(context.Background(), path) {
		t.Fatalf("thumbnail metadata/blob missing: %q %v", path, ok)
	}
}

func TestResourceDownloadWithoutDerivativeEnqueuesJob(t *testing.T) {
	resourceID := uuid.New()
	userID := uuid.New()
	store := newJobTestStore()
	resource := domain.Resource{ID: resourceID, UserID: userID, MimeType: "image/jpeg", StoragePath: "resources/" + userID.String() + "/" + resourceID.String()}
	store.resources[resourceID] = resource
	jobs := &jobTestJobs{due: nil}
	blobs := newJobTestBlobs()
	blobs.objects[resource.StoragePath] = []byte("original")
	service := newJobTestService(store, jobs, blobs, &jobTestImages{}, &jobTestVideos{}, jobTestConfigs{}, &jobTestCompletions{})
	download, err := service.DownloadThumbnail(context.Background(), userID.String(), resourceID)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if string(download.Data) != "original" {
		t.Fatalf("download data = %q", download.Data)
	}
	if len(jobs.enqueued) != 1 || jobs.enqueued[0] != domain.ResourceJobImageThumb {
		t.Fatalf("enqueued = %v", jobs.enqueued)
	}
}
