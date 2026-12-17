package stream

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	sse "github.com/tmaxmax/go-sse"
)

// runLog is the go-sse Replayer. It keeps each active run's chunks in memory and
// falls back to the store for runs it does not hold (another process, or after a
// restart). Notifications without an ID are never stored.
type runLog struct {
	mu      sync.Mutex
	runs    map[string]*runEntry
	store   EventStore
	timeout time.Duration
	logger  *slog.Logger
}

type runEntry struct {
	msgs       []*sse.Message
	seqs       []int64
	lastPut    time.Time
	finishedAt time.Time
}

func (l *runLog) Put(m *sse.Message, topics []string) (*sse.Message, error) {
	if len(topics) == 0 {
		return nil, sse.ErrNoTopic
	}
	id := m.ID.String()
	if id == "" {
		return m, nil
	}
	seq, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return m, nil
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, topic := range topics {
		if !strings.HasPrefix(topic, runTopicPrefix) {
			continue
		}
		entry := l.runs[topic]
		if entry == nil {
			entry = &runEntry{}
			l.runs[topic] = entry
		}
		entry.msgs = append(entry.msgs, m)
		entry.seqs = append(entry.seqs, seq)
		entry.lastPut = now
	}
	return m, nil
}

func (l *runLog) Replay(sub sse.Subscription) error {
	after := int64(0) // sequences start at 1, so 0 replays everything
	if id := sub.LastEventID.String(); id != "" {
		if n, err := strconv.ParseInt(id, 10, 64); err == nil {
			after = n
		}
	}
	sent := false
	for _, topic := range sub.Topics {
		if !strings.HasPrefix(topic, runTopicPrefix) {
			continue
		}
		msgs, ok := l.snapshot(topic, after)
		if !ok {
			msgs = l.fromStore(topic, after)
		}
		for _, m := range msgs {
			if err := sub.Client.Send(m); err != nil {
				return err
			}
			sent = true
		}
	}
	if sent {
		return sub.Client.Flush()
	}
	return nil
}

func (l *runLog) snapshot(topic string, after int64) ([]*sse.Message, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.runs[topic]
	if entry == nil {
		return nil, false
	}
	out := make([]*sse.Message, 0, len(entry.msgs))
	for i, seq := range entry.seqs {
		if seq > after {
			out = append(out, entry.msgs[i])
		}
	}
	return out, true
}

func (l *runLog) fromStore(topic string, after int64) []*sse.Message {
	if l.store == nil {
		return nil
	}
	runID, err := uuid.Parse(strings.TrimPrefix(topic, runTopicPrefix))
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), l.timeout)
	defer cancel()
	events, err := l.store.RunEventsAfter(ctx, runID, after)
	if err != nil {
		l.logger.Warn("replaying run events from the store", "runId", runID, "err", err)
		return nil
	}
	out := make([]*sse.Message, 0, len(events))
	for _, e := range events {
		msg := &sse.Message{ID: sse.ID(strconv.FormatInt(e.Seq, 10))}
		if e.Part == donePartJSON {
			msg.AppendData(doneMarker)
		} else {
			msg.AppendData(e.Part)
		}
		out = append(out, msg)
	}
	return out
}

func (l *runLog) lastSeq(topic string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.runs[topic]
	if entry == nil || len(entry.seqs) == 0 {
		return 0
	}
	return entry.seqs[len(entry.seqs)-1]
}

func (l *runLog) finish(topic string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if entry := l.runs[topic]; entry != nil {
		entry.finishedAt = now
	}
}

func (l *runLog) prune(now time.Time, retention, idle time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for topic, entry := range l.runs {
		finishedLongAgo := !entry.finishedAt.IsZero() && now.Sub(entry.finishedAt) > retention
		abandoned := entry.finishedAt.IsZero() && now.Sub(entry.lastPut) > idle
		if finishedLongAgo || abandoned {
			delete(l.runs, topic)
		}
	}
}
