package chat

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// EventCleanupArgs is the periodic job that drops expired run events. Messages
// keep the durable result; expired events only stop old runs from resuming.
type EventCleanupArgs struct{}

func (EventCleanupArgs) Kind() string { return "chat_run_event_cleanup" }

func (EventCleanupArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: time.Hour}}
}

// EventPruner deletes run events older than a cutoff.
type EventPruner interface {
	DeleteRunEventsBefore(ctx context.Context, beforeMs int64) (int64, error)
}

// EventCleanupWorker runs EventCleanupArgs.
type EventCleanupWorker struct {
	river.WorkerDefaults[EventCleanupArgs]
	events    EventPruner
	retention time.Duration
}

func NewEventCleanupWorker(events EventPruner, retention time.Duration) *EventCleanupWorker {
	return &EventCleanupWorker{events: events, retention: retention}
}

func (w *EventCleanupWorker) Work(ctx context.Context, _ *river.Job[EventCleanupArgs]) error {
	deleted, err := w.events.DeleteRunEventsBefore(ctx, time.Now().Add(-w.retention).UnixMilli())
	if err != nil {
		return err
	}
	if deleted > 0 {
		slog.InfoContext(ctx, "expired chat run events deleted", "count", deleted)
	}
	return nil
}
