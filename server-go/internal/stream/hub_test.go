package stream

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeStore struct {
	mu     sync.Mutex
	events []RunEvent
}

func (s *fakeStore) InsertRunEvents(_ context.Context, events []RunEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, events...)
	return nil
}

func (s *fakeStore) RunEventsAfter(_ context.Context, runID uuid.UUID, after int64) ([]RunEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RunEvent
	for _, e := range s.events {
		if e.RunID == runID && e.Seq > after {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *fakeStore) MaxRunEventSeq(_ context.Context, runID uuid.UUID) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var m int64
	for _, e := range s.events {
		if e.RunID == runID && e.Seq > m {
			m = e.Seq
		}
	}
	return m, nil
}

func (s *fakeStore) count(runID uuid.UUID) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, e := range s.events {
		if e.RunID == runID {
			n++
		}
	}
	return n
}

func newTestHub(t *testing.T, store *fakeStore, opts Options) (*Hub, *httptest.Server) {
	t.Helper()
	hub := NewHub(store, opts)
	ctx, cancel := context.WithCancel(context.Background())
	hub.Start(ctx)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /run/{id}", func(w http.ResponseWriter, r *http.Request) {
		hub.ServeRun(w, r, uuid.MustParse(r.PathValue("id")))
	})
	mux.HandleFunc("GET /topic/{name}", func(w http.ResponseWriter, r *http.Request) {
		hub.ServeTopic(w, r, r.PathValue("name"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		srv.Close()
		cancel()
		_ = hub.Shutdown(context.Background())
	})
	return hub, srv
}

var idLine = regexp.MustCompile(`(?m)^id: ?(\d+)$`)
var dataLine = regexp.MustCompile(`(?m)^data: ?(.*)$`)

// readRun reads a run stream to completion (the server closes it after [DONE]).
func readRun(t *testing.T, url, lastEventID string) (ids []string, data []string, raw string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := res.Header.Get(ProtocolHeader); got != "v1" {
		t.Errorf("%s = %q, want v1", ProtocolHeader, got)
	}
	if got := res.Header.Get("X-Accel-Buffering"); got != "no" {
		t.Errorf("X-Accel-Buffering = %q", got)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("reading the run stream: %v", err)
	}
	raw = string(body)
	for _, m := range idLine.FindAllStringSubmatch(raw, -1) {
		ids = append(ids, m[1])
	}
	for _, m := range dataLine.FindAllStringSubmatch(raw, -1) {
		data = append(data, m[1])
	}
	return ids, data, raw
}

func publishAll(t *testing.T, hub *Hub, runID uuid.UUID, deltas ...string) {
	t.Helper()
	ctx := context.Background()
	for _, d := range deltas {
		if _, err := hub.Publish(ctx, runID, map[string]string{"type": "text-delta", "id": "t1", "delta": d}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFinishedRunReplaysFromTheStartAndEndsAfterDone(t *testing.T) {
	hub, srv := newTestHub(t, &fakeStore{}, Options{})
	runID := uuid.New()
	publishAll(t, hub, runID, "你", "好😀", "!")
	if err := hub.Finish(context.Background(), runID); err != nil {
		t.Fatal(err)
	}
	ids, data, _ := readRun(t, srv.URL+"/run/"+runID.String(), "")
	if strings.Join(ids, ",") != "1,2,3,4" {
		t.Fatalf("ids = %v", ids)
	}
	if data[len(data)-1] != "[DONE]" || !strings.Contains(data[1], "好😀") {
		t.Fatalf("data = %v", data)
	}
}

func TestLiveSubscriberGetsChunksAsTheyArePublished(t *testing.T) {
	hub, srv := newTestHub(t, &fakeStore{}, Options{})
	runID := uuid.New()
	publishAll(t, hub, runID, "early") // published before the client connects

	type result struct {
		ids  []string
		data []string
	}
	got := make(chan result, 1)
	go func() {
		ids, data, _ := readRun(t, srv.URL+"/run/"+runID.String(), "")
		got <- result{ids, data}
	}()
	time.Sleep(150 * time.Millisecond)
	publishAll(t, hub, runID, "late-1", "late-2")
	if err := hub.Finish(context.Background(), runID); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-got:
		if strings.Join(r.ids, ",") != "1,2,3,4" {
			t.Fatalf("ids = %v (no gap or duplicate between replay and live)", r.ids)
		}
		if !strings.Contains(r.data[0], "early") || !strings.Contains(r.data[2], "late-2") {
			t.Fatalf("data = %v", r.data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("live subscriber never finished")
	}
}

func TestLastEventIDContinuesAfterThatSequence(t *testing.T) {
	hub, srv := newTestHub(t, &fakeStore{}, Options{})
	runID := uuid.New()
	publishAll(t, hub, runID, "a", "b", "c", "d")
	_ = hub.Finish(context.Background(), runID)
	ids, _, _ := readRun(t, srv.URL+"/run/"+runID.String(), "2")
	if strings.Join(ids, ",") != "3,4,5" {
		t.Fatalf("ids = %v, want 3,4,5", ids)
	}
}

func TestEventsArePersistedAndReplayedFromTheStoreWhenNotInMemory(t *testing.T) {
	store := &fakeStore{}
	hub, _ := newTestHub(t, store, Options{FlushInterval: 20 * time.Millisecond})
	runID := uuid.New()
	publishAll(t, hub, runID, "x", "y")
	_ = hub.Finish(context.Background(), runID)
	deadline := time.Now().Add(2 * time.Second)
	for store.count(runID) < 3 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := store.count(runID); n != 3 {
		t.Fatalf("persisted %d events, want 3", n)
	}

	// A second hub (another process, or after a restart) has nothing in memory.
	_, other := newTestHub(t, store, Options{})
	ids, data, _ := readRun(t, other.URL+"/run/"+runID.String(), "")
	if strings.Join(ids, ",") != "1,2,3" || data[2] != "[DONE]" {
		t.Fatalf("ids = %v data = %v", ids, data)
	}
}

func TestRepublishingARunContinuesItsSequence(t *testing.T) {
	store := &fakeStore{}
	store.events = []RunEvent{{RunID: uuid.Nil, Seq: 1}}
	runID := uuid.New()
	store.events = append(store.events, RunEvent{RunID: runID, Seq: 1, Part: `{}`}, RunEvent{RunID: runID, Seq: 2, Part: `{}`})
	hub, _ := newTestHub(t, store, Options{})
	seq, err := hub.Publish(context.Background(), runID, map[string]string{"type": "abort"})
	if err != nil {
		t.Fatal(err)
	}
	if seq != 3 {
		t.Fatalf("seq = %d, want 3 after the stored events", seq)
	}
}

func TestTopicBroadcastsAndHeartbeat(t *testing.T) {
	hub, srv := newTestHub(t, &fakeStore{}, Options{Heartbeat: 50 * time.Millisecond})
	topic := UserTopic(uuid.New())
	_ = hub.Broadcast(topic, map[string]string{"type": "before-subscribe"})

	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/topic/"+topic, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = hub.Broadcast(topic, map[string]string{"type": "run.finished"})
		_ = hub.Broadcast(UserTopic(uuid.New()), map[string]string{"type": "someone-else"})
	}()
	body, _ := io.ReadAll(res.Body) // ends when ctx times out
	raw := string(body)
	if !strings.Contains(raw, `"run.finished"`) {
		t.Fatalf("missing broadcast: %q", raw)
	}
	if strings.Contains(raw, "before-subscribe") || strings.Contains(raw, "someone-else") {
		t.Fatalf("got a notification it should not: %q", raw)
	}
	if !strings.Contains(raw, "ping") {
		t.Fatalf("no heartbeat: %q", raw)
	}
}
