package integration

import (
	"context"
	"sync"
	"testing"

	"github.com/crayonlu/mosaic/server-go/internal/service"
	"github.com/crayonlu/mosaic/server-go/internal/store"
)

type countingImages struct{ calls int }

func (c *countingImages) CreateThumbnail(data []byte) ([]byte, error) { c.calls++; return data, nil }
func (c *countingImages) CreateOptimized(data []byte) ([]byte, error) { c.calls++; return data, nil }

type countingVideos struct{ calls int }

func (c *countingVideos) CreateThumbnail(_ context.Context, data []byte) ([]byte, error) {
	c.calls++
	return data, nil
}
func (c *countingVideos) CreateOptimized(_ context.Context, data []byte) ([]byte, error) {
	c.calls++
	return data, nil
}

func TestResourceUploadJobsAndWorker(t *testing.T) {
	h := newHarness(t)
	h.configs.vision = true
	h.chat.script = []string{"A test image."}
	blobs := &stubBlobs{}
	resourceStore := store.NewResourceStore(h.pool)
	images := &countingImages{}
	videos := &countingVideos{}
	svc := service.NewResourceService(
		resourceStore, blobs, images, videos, stubAvatars{}, "local", h.configs, h.chat,
	).WithResourceJobs(resourceStore)

	view, err := svc.UploadResource(context.Background(), h.userID.String(), service.CreateResourceRequest{
		Filename: "photo.jpg", MimeType: "image/jpeg", FileSize: 4,
		Metadata: map[string]any{"width": 10, "height": 10},
	}, []byte("image-bytes"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if images.calls != 0 || videos.calls != 0 {
		t.Fatalf("upload performed processor work: images=%d videos=%d", images.calls, videos.calls)
	}

	rows, err := h.pool.Query(context.Background(),
		`SELECT job_type, status FROM resource_jobs WHERE resource_id = $1 ORDER BY job_type`, view.ID)
	if err != nil {
		t.Fatalf("query jobs: %v", err)
	}
	var jobTypes []string
	for rows.Next() {
		var jobType, status string
		if err := rows.Scan(&jobType, &status); err != nil {
			t.Fatalf("scan job: %v", err)
		}
		if status != "pending" {
			t.Fatalf("job %s status = %s, want pending", jobType, status)
		}
		jobTypes = append(jobTypes, jobType)
	}
	rows.Close()
	if len(jobTypes) != 3 {
		t.Fatalf("jobs = %v, want 3", jobTypes)
	}

	if _, err := svc.ProcessDueJobs(context.Background()); err != nil {
		t.Fatalf("worker: %v", err)
	}
	if images.calls != 2 || videos.calls != 0 {
		t.Fatalf("worker calls: images=%d videos=%d", images.calls, videos.calls)
	}

	var completed int
	if err := h.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM resource_jobs WHERE resource_id = $1 AND status = 'completed'`, view.ID).Scan(&completed); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if completed != 3 {
		t.Fatalf("completed jobs = %d, want 3", completed)
	}
	if _, ok := blobs.store["resources/"+h.userID.String()+"/"+view.ID.String()+"_thumb.jpg"]; !ok {
		t.Fatal("image thumbnail blob missing")
	}

}
func TestResourceWorkersClaimOnce(t *testing.T) {
	h := newHarness(t)
	h.configs.vision = true
	h.chat.script = []string{"A test image."}
	blobs := &stubBlobs{}
	resourceStore := store.NewResourceStore(h.pool)
	images := &countingImages{}
	videos := &countingVideos{}
	svc := service.NewResourceService(
		resourceStore, blobs, images, videos, stubAvatars{}, "local", h.configs, h.chat,
	).WithResourceJobs(resourceStore)

	uploaded, err := svc.UploadResource(context.Background(), h.userID.String(), service.CreateResourceRequest{
		Filename: "photo.jpg", MimeType: "image/jpeg", FileSize: 4,
	}, []byte("image-bytes"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := svc.ProcessDueJobs(context.Background()); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("worker: %v", err)
		}
	}

	var completed, attempts int
	if err := h.pool.QueryRow(context.Background(),
		`SELECT count(*), coalesce(sum(attempts),0) FROM resource_jobs WHERE status='completed' AND resource_id=$1`, uploaded.ID).Scan(&completed, &attempts); err != nil {
		t.Fatalf("query jobs: %v", err)
	}
	if completed != 3 {
		t.Fatalf("completed jobs = %d, want 3", completed)
	}
	if attempts != 0 {
		t.Fatalf("completed jobs had retries = %d, want 0", attempts)
	}
	if images.calls != 2 {
		t.Fatalf("image processor calls = %d, want 2", images.calls)
	}
}
