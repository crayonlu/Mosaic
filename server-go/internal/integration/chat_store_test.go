package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/store"
)

func TestChatStoreRunLifecycle(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	chats := store.NewChatStore(h.pool)
	memo := h.seedMemoRow(t, "a memo to chat about")
	botID := seedAutoReplyBot(t, h)
	now := time.Now().UnixMilli()
	revision := int32(1)

	conv, err := chats.EnsureConversation(ctx, h.userID, memo.id, botID, &revision, now)
	if err != nil {
		t.Fatal(err)
	}
	again, err := chats.EnsureConversation(ctx, h.userID, memo.id, botID, &revision, now+5)
	if err != nil || again.ID != conv.ID {
		t.Fatalf("second ensure = %v, %v; want the same conversation", again.ID, err)
	}
	if _, err := chats.EnsureConversation(ctx, uuid.New(), memo.id, botID, &revision, now); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("another user's ensure err = %v, want not found", err)
	}

	enqueued := 0
	enqueue := func(ctx context.Context, tx pgx.Tx, runID uuid.UUID) (int64, error) {
		enqueued++
		// The run row must be visible inside the transaction.
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM runs WHERE id = $1`, runID).Scan(&status); err != nil {
			return 0, err
		}
		return 4242, nil
	}
	clientID := uuid.New()
	userMsg := &chat.Message{
		ID: uuid.New(), ClientMessageID: &clientID,
		Parts: []chat.Part{{"type": "text", "text": "你好"}},
	}
	in := chat.StartRunInput{
		ConversationID: conv.ID, Trigger: chat.TriggerUser, UserMessage: userMsg,
		AssistantMessageID: uuid.New(), Model: "m", Now: now + 10,
	}
	started, err := chats.StartRun(ctx, in, enqueue)
	if err != nil {
		t.Fatal(err)
	}
	if started.Existing || started.Run.Status != chat.RunQueued || started.Run.RiverJobID == nil || *started.Run.RiverJobID != 4242 {
		t.Fatalf("started = %+v", started)
	}

	// Re-sending the same client message returns the same run without enqueueing.
	resend := in
	resend.AssistantMessageID = uuid.New()
	dup, err := chats.StartRun(ctx, resend, enqueue)
	if err != nil || !dup.Existing || dup.Run.ID != started.Run.ID || enqueued != 1 {
		t.Fatalf("resend = %+v, %v (enqueued %d)", dup, err, enqueued)
	}

	// A different message while a run is live is rejected.
	other := uuid.New()
	second := chat.StartRunInput{
		ConversationID: conv.ID, Trigger: chat.TriggerUser,
		UserMessage:        &chat.Message{ID: uuid.New(), ClientMessageID: &other, Parts: []chat.Part{{"type": "text", "text": "again"}}},
		AssistantMessageID: uuid.New(), Now: now + 20,
	}
	if _, err := chats.StartRun(ctx, second, enqueue); !errors.Is(err, chat.ErrRunActive) {
		t.Fatalf("second live run err = %v, want ErrRunActive", err)
	}
	if _, err := chats.MessageByID(ctx, second.UserMessage.ID); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("rejected send left its user message behind: %v", err)
	}

	if ok, err := chats.MarkRunRunning(ctx, started.Run.ID, now+30); err != nil || !ok {
		t.Fatalf("mark running = %v, %v", ok, err)
	}
	if err := chats.CheckpointAssistant(ctx, started.Assistant.ID, []chat.Part{{"type": "text", "text": "半"}}, now+35); err != nil {
		t.Fatal(err)
	}
	active, err := chats.ActiveRun(ctx, conv.ID)
	if err != nil || active.ID != started.Run.ID {
		t.Fatalf("active run = %v, %v", active.ID, err)
	}

	final := []chat.Part{{"type": "text", "text": "你好呀", "state": "done"}}
	ok, err := chats.FinishRun(ctx, chat.FinishRunInput{
		RunID: started.Run.ID, RunStatus: chat.RunSucceeded, MessageStatus: chat.StatusCompleted,
		Parts: final, Usage: map[string]int{"totalTokens": 3}, StepCount: 1,
		MessageMetaKey: "finishReason", MessageMetaVal: "stop", Now: now + 40,
	})
	if err != nil || !ok {
		t.Fatalf("finish = %v, %v", ok, err)
	}
	// Finishing twice is a no-op.
	if ok, err := chats.FinishRun(ctx, chat.FinishRunInput{RunID: started.Run.ID, RunStatus: chat.RunFailed,
		MessageStatus: chat.StatusFailed, Now: now + 50}); err != nil || ok {
		t.Fatalf("second finish = %v, %v; want false", ok, err)
	}
	if _, err := chats.ActiveRun(ctx, conv.ID); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("active run after finish: %v", err)
	}
	if c, _ := chats.ConversationByID(ctx, h.userID, conv.ID); c.ActiveRunID != nil {
		t.Fatalf("conversation still points at a run: %v", c.ActiveRunID)
	}

	msgs, err := chats.Messages(ctx, conv.ID, 0, 50)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("messages = %d, %v", len(msgs), err)
	}
	if msgs[0].Role != "user" || msgs[0].Text() != "你好" || msgs[1].Role != "assistant" ||
		msgs[1].Status != chat.StatusCompleted || msgs[1].Text() != "你好呀" || msgs[1].Metadata["finishReason"] != "stop" {
		t.Fatalf("messages = %+v", msgs)
	}

	// A new turn is allowed once the previous run ended.
	if _, err := chats.StartRun(ctx, second, nil); err != nil {
		t.Fatalf("next turn: %v", err)
	}
	if c, err := chats.ConversationForRun(ctx, started.Run.ID); err != nil || c.ID != conv.ID {
		t.Fatalf("conversation for run = %v, %v", c.ID, err)
	}
	if _, err := chats.RunForUser(ctx, uuid.New(), started.Run.ID); !errors.Is(err, domain.ErrNoRows) {
		t.Fatalf("another user's run lookup err = %v", err)
	}
}
