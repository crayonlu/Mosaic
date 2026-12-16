package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/store"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

// seedRun creates a conversation, an assistant message and a run for it.
func seedRun(t *testing.T, h *harness) (conversationID, messageID, runID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	memo := h.seedMemoRow(t, "a memo with a chat run")
	botID := seedAutoReplyBot(t, h)
	now := time.Now().UnixMilli()
	conversationID, messageID, runID = uuid.New(), uuid.New(), uuid.New()
	steps := []struct {
		what string
		sql  string
		args []any
	}{
		{"conversation", `INSERT INTO conversations (id, user_id, memo_id, bot_id, revision_number,
		   last_message_at, created_at, updated_at) VALUES ($1, $2, $3, $4, 1, $5, $5, $5)`,
			[]any{conversationID, h.userID, memo.id, botID, now}},
		{"assistant message", `INSERT INTO messages (id, conversation_id, role, status, created_at, updated_at)
		   VALUES ($1, $2, 'assistant', 'streaming', $3, $3)`,
			[]any{messageID, conversationID, now}},
		{"run", `INSERT INTO runs (id, conversation_id, assistant_message_id, trigger, status, created_at)
		   VALUES ($1, $2, $3, 'user', 'running', $4)`,
			[]any{runID, conversationID, messageID, now}},
	}
	for _, s := range steps {
		if _, err := h.pool.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatalf("seeding the %s: %v", s.what, err)
		}
	}
	return conversationID, messageID, runID
}

func TestRunEventStoreRoundTrip(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_, _, runID := seedRun(t, h)
	events := store.NewRunEventStore(h.pool)

	now := time.Now().UnixMilli()
	batch := []stream.RunEvent{
		{RunID: runID, Seq: 1, Part: `{"type":"start","messageId":"m"}`, CreatedAt: 1}, // far older than anything other tests write
		{RunID: runID, Seq: 2, Part: `{"type":"text-delta","id":"t","delta":"你好😀"}`, CreatedAt: now},
		{RunID: runID, Seq: 3, Part: `"[DONE]"`, CreatedAt: now},
	}
	if err := events.InsertRunEvents(ctx, batch); err != nil {
		t.Fatal(err)
	}
	// A retried flush must not fail or duplicate.
	if err := events.InsertRunEvents(ctx, batch[1:]); err != nil {
		t.Fatal(err)
	}

	maxSeq, err := events.MaxRunEventSeq(ctx, runID)
	if err != nil || maxSeq != 3 {
		t.Fatalf("max seq = %d, %v; want 3", maxSeq, err)
	}
	if empty, _ := events.MaxRunEventSeq(ctx, uuid.New()); empty != 0 {
		t.Fatalf("max seq of unknown run = %d, want 0", empty)
	}

	after1, err := events.RunEventsAfter(ctx, runID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(after1) != 2 || after1[0].Seq != 2 || after1[1].Seq != 3 {
		t.Fatalf("events after 1 = %+v", after1)
	}
	var delta map[string]string
	if err := json.Unmarshal([]byte(after1[0].Part), &delta); err != nil || delta["delta"] != "你好😀" {
		t.Fatalf("delta part = %q (%v)", after1[0].Part, err)
	}
	// The [DONE] marker round-trips exactly, which the hub relies on.
	if after1[1].Part != `"[DONE]"` {
		t.Fatalf("done part = %q", after1[1].Part)
	}

	// The cutoff only matches this test's oldest event, so events left by other
	// tests sharing the database are not counted.
	deleted, err := events.DeleteRunEventsBefore(ctx, 1_000)
	if err != nil || deleted != 1 {
		t.Fatalf("deleted = %d, %v; want 1", deleted, err)
	}
	all, _ := events.RunEventsAfter(ctx, runID, 0)
	if len(all) != 2 {
		t.Fatalf("remaining = %d, want 2", len(all))
	}
}
