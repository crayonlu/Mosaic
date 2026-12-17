// Package stream fans UI Message Stream chunks out to SSE clients. Each run has
// an ordered event log: live chunks go to subscribers immediately, a copy stays
// in memory while the run is active so reconnecting clients can replay it, and
// every chunk is persisted to run_events in batches. User and admin topics carry
// small notifications without replay.
package stream

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	sse "github.com/tmaxmax/go-sse"
)

const (
	// ProtocolHeader marks a response as an AI SDK UI Message Stream.
	ProtocolHeader = "x-vercel-ai-ui-message-stream"
	// AdminTopic carries dashboard notifications.
	AdminTopic = "mosaic:admin"

	doneMarker     = "[DONE]"
	donePartJSON   = `"[DONE]"`
	pingTopic      = "mosaic:ping"
	runTopicPrefix = "run:"
)

// RunTopic is the topic a run's chunks are published on.
func RunTopic(id uuid.UUID) string { return runTopicPrefix + id.String() }

// UserTopic carries notifications for one user's clients.
func UserTopic(id uuid.UUID) string { return "user:" + id.String() }

// RunEvent is one persisted chunk. Part is the chunk JSON; the [DONE] marker is
// stored as the JSON string "[DONE]".
type RunEvent struct {
	RunID     uuid.UUID
	Seq       int64
	Part      string
	CreatedAt int64
}

// EventStore persists run events.
type EventStore interface {
	InsertRunEvents(ctx context.Context, events []RunEvent) error
	RunEventsAfter(ctx context.Context, runID uuid.UUID, afterSeq int64) ([]RunEvent, error)
	MaxRunEventSeq(ctx context.Context, runID uuid.UUID) (int64, error)
}

// Options tunes a Hub. Zero values take the defaults.
type Options struct {
	Heartbeat     time.Duration // comment ping to keep proxies from timing out; default 15s
	FlushInterval time.Duration // how often buffered events are written; default 100ms
	Retention     time.Duration // how long a finished run stays replayable from memory; default 2m
	IdleRetention time.Duration // drop unfinished runs that published nothing for this long; default 1h
	StoreTimeout  time.Duration // bound on store reads and writes; default 5s
	Logger        *slog.Logger
}

func (o Options) withDefaults() Options {
	if o.Heartbeat <= 0 {
		o.Heartbeat = 15 * time.Second
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = 100 * time.Millisecond
	}
	if o.Retention <= 0 {
		o.Retention = 2 * time.Minute
	}
	if o.IdleRetention <= 0 {
		o.IdleRetention = time.Hour
	}
	if o.StoreTimeout <= 0 {
		o.StoreTimeout = 5 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return o
}

type runState struct {
	mu     sync.Mutex
	seq    int64
	loaded bool
}

// Hub owns the SSE provider and the run event logs. A run must be published
// from one goroutine at a time.
type Hub struct {
	joe   *sse.Joe
	log   *runLog
	store EventStore
	opts  Options

	mu   sync.Mutex
	runs map[uuid.UUID]*runState

	pendingMu sync.Mutex
	pending   []RunEvent

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// NewHub builds a hub over store. Call Start to run its background loops.
func NewHub(store EventStore, opts Options) *Hub {
	opts = opts.withDefaults()
	log := &runLog{runs: map[string]*runEntry{}, store: store, timeout: opts.StoreTimeout, logger: opts.Logger}
	return &Hub{
		joe:   &sse.Joe{Replayer: log},
		log:   log,
		store: store,
		opts:  opts,
		runs:  map[uuid.UUID]*runState{},
		stop:  make(chan struct{}),
	}
}

// Start runs the heartbeat and the batched persistence loop until ctx ends or
// Shutdown is called.
func (h *Hub) Start(ctx context.Context) {
	h.wg.Add(2)
	go h.every(ctx, h.opts.Heartbeat, h.ping)
	go h.every(ctx, h.opts.FlushInterval, func() {
		h.flush(ctx)
		h.log.prune(time.Now(), h.opts.Retention, h.opts.IdleRetention)
	})
}

// Shutdown stops the loops, writes buffered events and closes every stream.
func (h *Hub) Shutdown(ctx context.Context) error {
	h.stopOnce.Do(func() { close(h.stop) })
	h.wg.Wait()
	h.flush(ctx)
	err := h.joe.Shutdown(ctx)
	if errors.Is(err, sse.ErrProviderClosed) {
		return nil
	}
	return err
}

func (h *Hub) every(ctx context.Context, d time.Duration, fn func()) {
	defer h.wg.Done()
	ticker := time.NewTicker(d)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.stop:
			return
		case <-ticker.C:
			fn()
		}
	}
}

func (h *Hub) ping() {
	msg := &sse.Message{}
	msg.AppendComment("ping")
	_ = h.joe.Publish(msg, []string{pingTopic})
}

// Publish sends one UI Message Stream chunk on a run and returns its sequence.
func (h *Hub) Publish(ctx context.Context, runID uuid.UUID, chunk any) (int64, error) {
	data, err := json.Marshal(chunk)
	if err != nil {
		return 0, err
	}
	return h.publish(ctx, runID, string(data))
}

// Finish ends a run's stream with the [DONE] marker. Subscribers disconnect
// after receiving it, and the run stays replayable for the retention window.
func (h *Hub) Finish(ctx context.Context, runID uuid.UUID) error {
	_, err := h.publish(ctx, runID, doneMarker)
	h.mu.Lock()
	delete(h.runs, runID)
	h.mu.Unlock()
	h.log.finish(RunTopic(runID), time.Now())
	return err
}

func (h *Hub) publish(ctx context.Context, runID uuid.UUID, data string) (int64, error) {
	h.mu.Lock()
	state, ok := h.runs[runID]
	if !ok {
		state = &runState{}
		h.runs[runID] = state
	}
	h.mu.Unlock()

	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.loaded {
		// Continue an existing log (a rescued run) instead of reusing sequence numbers.
		start := h.log.lastSeq(RunTopic(runID))
		if h.store != nil {
			readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.opts.StoreTimeout)
			stored, err := h.store.MaxRunEventSeq(readCtx, runID)
			cancel()
			if err != nil {
				return 0, err
			}
			start = max(start, stored)
		}
		state.seq = start
		state.loaded = true
	}
	state.seq++
	seq := state.seq

	part := data
	if data == doneMarker {
		part = donePartJSON
	}
	h.pendingMu.Lock()
	h.pending = append(h.pending, RunEvent{RunID: runID, Seq: seq, Part: part, CreatedAt: time.Now().UnixMilli()})
	h.pendingMu.Unlock()

	msg := &sse.Message{ID: sse.ID(strconv.FormatInt(seq, 10))}
	msg.AppendData(data)
	return seq, h.joe.Publish(msg, []string{RunTopic(runID)})
}

// Broadcast sends a notification on a user or admin topic. It is not replayed.
func (h *Hub) Broadcast(topic string, event any) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	msg := &sse.Message{}
	msg.AppendData(string(data))
	return h.joe.Publish(msg, []string{topic})
}

func (h *Hub) flush(ctx context.Context) {
	h.pendingMu.Lock()
	batch := h.pending
	h.pending = nil
	h.pendingMu.Unlock()
	if len(batch) == 0 || h.store == nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.opts.StoreTimeout)
	defer cancel()
	if err := h.store.InsertRunEvents(writeCtx, batch); err != nil {
		h.opts.Logger.Warn("persisting run events", "count", len(batch), "err", err)
	}
}

// ServeRun streams a run as an AI SDK UI Message Stream. Without Last-Event-ID
// it replays the run from the start (AI SDK resume semantics); with a numeric
// Last-Event-ID it continues after that sequence. It returns after [DONE].
func (h *Hub) ServeRun(w http.ResponseWriter, r *http.Request, runID uuid.UUID) {
	h.serve(w, r, true, RunTopic(runID))
}

// ServeTopic streams notifications on topic until the client disconnects.
func (h *Hub) ServeTopic(w http.ResponseWriter, r *http.Request, topic string) {
	h.serve(w, r, false, topic)
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request, untilDone bool, topic string) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	sess, err := sse.Upgrade(w, r)
	if err != nil {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	header := w.Header()
	if untilDone {
		header.Set(ProtocolHeader, "v1")
	}
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Accel-Buffering", "no")

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var client sse.MessageWriter = sess
	if untilDone {
		client = &terminating{sess: sess, cancel: cancel}
	} else if err := sess.Flush(); err != nil {
		// Send headers now so the client knows the subscription is open.
		return
	}
	err = h.joe.Subscribe(ctx, sse.Subscription{
		Client:      client,
		LastEventID: sess.LastEventID,
		Topics:      []string{topic, pingTopic},
	})
	if err != nil && !errors.Is(err, sse.ErrProviderClosed) {
		h.opts.Logger.Debug("sse subscription ended", "topic", topic, "err", err)
	}
}

// terminating ends a run subscription once [DONE] has been flushed.
type terminating struct {
	sess   *sse.Session
	cancel context.CancelFunc
	done   bool
}

func (t *terminating) Send(m *sse.Message) error {
	if t.done {
		return nil
	}
	if err := t.sess.Send(m); err != nil {
		return err
	}
	if strings.Contains(m.String(), "data: "+doneMarker) {
		t.done = true
	}
	return nil
}

func (t *terminating) Flush() error {
	err := t.sess.Flush()
	if t.done {
		t.cancel()
	}
	return err
}
