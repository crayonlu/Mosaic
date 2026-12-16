package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

var _ stream.EventStore = (*RunEventStore)(nil)

// RunEventStore persists the UI Message Stream chunks of chat runs so clients
// can resume a run that is no longer held in memory.
type RunEventStore struct {
	pool *pgxpool.Pool
}

func NewRunEventStore(pool *pgxpool.Pool) *RunEventStore {
	return &RunEventStore{pool: pool}
}

// InsertRunEvents writes a batch. Re-sent sequences are ignored, so a retried
// flush cannot duplicate events.
func (s *RunEventStore) InsertRunEvents(ctx context.Context, events []stream.RunEvent) error {
	if len(events) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, e := range events {
		batch.Queue(
			`INSERT INTO run_events (run_id, seq, part, created_at)
			 VALUES ($1, $2, $3::jsonb, $4)
			 ON CONFLICT (run_id, seq) DO NOTHING`,
			e.RunID, e.Seq, e.Part, e.CreatedAt)
	}
	return s.pool.SendBatch(ctx, batch).Close()
}

// RunEventsAfter returns a run's events with seq greater than afterSeq, in order.
func (s *RunEventStore) RunEventsAfter(
	ctx context.Context,
	runID uuid.UUID,
	afterSeq int64,
) ([]stream.RunEvent, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT seq, part::text, created_at FROM run_events
		 WHERE run_id = $1 AND seq > $2 ORDER BY seq`,
		runID, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stream.RunEvent
	for rows.Next() {
		e := stream.RunEvent{RunID: runID}
		if err := rows.Scan(&e.Seq, &e.Part, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// MaxRunEventSeq returns the highest stored sequence of a run, or 0.
func (s *RunEventStore) MaxRunEventSeq(ctx context.Context, runID uuid.UUID) (int64, error) {
	var seq int64
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(max(seq), 0) FROM run_events WHERE run_id = $1`, runID).Scan(&seq)
	return seq, err
}

// DeleteRunEventsBefore removes events older than beforeMs. Messages keep the
// durable result, so expired events only stop old runs from being resumable.
func (s *RunEventStore) DeleteRunEventsBefore(ctx context.Context, beforeMs int64) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM run_events WHERE created_at < $1`, beforeMs)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
