package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type backfilledMessage struct {
	id              uuid.UUID
	role            string
	status          string
	parts           []map[string]any
	legacyReplyID   *uuid.UUID
	clientMessageID *uuid.UUID
}

// TestLegacyBotRepliesBackfillIntoConversations seeds a legacy reply tree and
// checks that mosaic_backfill_bot_conversations copies it into one conversation
// with ordered UIMessages, applies the canonical-root rule, keeps assistant ids,
// maps statuses and image attachments, and is safe to run more than once.
func TestLegacyBotRepliesBackfillIntoConversations(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	memo := h.seedMemoRow(t, "a memo with legacy replies")
	botID := seedAutoReplyBot(t, h)
	now := time.Now().UnixMilli()

	exec := func(what, sql string, args ...any) {
		t.Helper()
		if _, err := h.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}

	root := uuid.New()
	exec("seeding the root reply",
		`INSERT INTO bot_replies (id, memo_id, bot_id, content, thinking_content, revision_number,
		   created_at, updated_at)
		 VALUES ($1, $2, $3, 'root answer', 'root thinking', 1, $4, $4)`,
		root, memo.id, botID, now)

	// A second root in the same thread loses to the earlier one, and its
	// descendants are dropped with it.
	dupRoot, dupChild := uuid.New(), uuid.New()
	exec("seeding a duplicate root",
		`INSERT INTO bot_replies (id, memo_id, bot_id, content, revision_number, created_at, updated_at)
		 VALUES ($1, $2, $3, 'duplicate root', 1, $4, $4)`,
		dupRoot, memo.id, botID, now+5)
	exec("seeding a child of the duplicate root",
		`INSERT INTO bot_replies (id, memo_id, bot_id, content, parent_reply_id, user_question,
		   revision_number, created_at, updated_at)
		 VALUES ($1, $2, $3, 'dup answer', $4, 'dup question', 1, $5, $5)`,
		dupChild, memo.id, botID, dupRoot, now+6)

	resourceID := uuid.New()
	exec("seeding an image resource",
		`INSERT INTO resources (id, user_id, memo_id, filename, resource_type, mime_type, file_size,
		   storage_type, storage_path, created_at, updated_at)
		 VALUES ($1, $2, $3, 'photo.png', 'image', 'image/png', 10, 'local', 'x/photo.png', $4, $4)`,
		resourceID, h.userID, memo.id, now)

	follow, clientRequest := uuid.New(), uuid.New()
	exec("seeding a follow-up",
		`INSERT INTO bot_replies (id, memo_id, bot_id, content, parent_reply_id, user_question,
		   revision_number, client_request_id, status, created_at, updated_at)
		 VALUES ($1, $2, $3, 'follow answer', $4, 'what is this?', 1, $5, 'completed', $6, $6)`,
		follow, memo.id, botID, root, clientRequest, now+10)
	exec("attaching the image",
		`INSERT INTO bot_reply_resources (reply_id, resource_id, sort_order, created_at)
		 VALUES ($1, $2, 0, $3)`,
		follow, resourceID, now+10)

	pending := uuid.New()
	exec("seeding a pending follow-up",
		`INSERT INTO bot_replies (id, memo_id, bot_id, content, parent_reply_id, user_question,
		   revision_number, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '', $4, 'still there?', 1, 'pending', $5, $5)`,
		pending, memo.id, botID, follow, now+20)

	for range 2 {
		exec("running the backfill", `SELECT mosaic_backfill_bot_conversations()`)
	}

	var conversations int
	if err := h.pool.QueryRow(ctx,
		`SELECT count(*) FROM conversations WHERE memo_id = $1 AND bot_id = $2 AND revision_number = 1`,
		memo.id, botID).Scan(&conversations); err != nil {
		t.Fatal(err)
	}
	if conversations != 1 {
		t.Fatalf("conversations = %d, want 1", conversations)
	}

	rows, err := h.pool.Query(ctx,
		`SELECT m.id, m.role, m.status, m.parts, m.legacy_reply_id, m.client_message_id
		 FROM messages m JOIN conversations c ON c.id = m.conversation_id
		 WHERE c.memo_id = $1
		 ORDER BY m.created_at, m.id`, memo.id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []backfilledMessage
	for rows.Next() {
		var m backfilledMessage
		var raw []byte
		if err := rows.Scan(&m.id, &m.role, &m.status, &raw, &m.legacyReplyID, &m.clientMessageID); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &m.parts); err != nil {
			t.Fatalf("decoding parts %s: %v", raw, err)
		}
		got = append(got, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	wantRoles := []string{"assistant", "user", "assistant", "user", "assistant"}
	if len(got) != len(wantRoles) {
		t.Fatalf("messages = %d, want %d: %+v", len(got), len(wantRoles), got)
	}
	for i, role := range wantRoles {
		if got[i].role != role {
			t.Errorf("message %d role = %s, want %s", i, got[i].role, role)
		}
	}
	for _, m := range got {
		if m.legacyReplyID != nil && (*m.legacyReplyID == dupRoot || *m.legacyReplyID == dupChild) {
			t.Errorf("duplicate-root reply %s was copied", *m.legacyReplyID)
		}
	}

	// Root answer: assistant id reuses the reply id; reasoning precedes text.
	rootMsg := got[0]
	if rootMsg.id != root || rootMsg.status != "completed" {
		t.Errorf("root message id=%s status=%s, want id %s completed", rootMsg.id, rootMsg.status, root)
	}
	if len(rootMsg.parts) != 2 || rootMsg.parts[0]["type"] != "reasoning" ||
		rootMsg.parts[0]["text"] != "root thinking" || rootMsg.parts[1]["type"] != "text" ||
		rootMsg.parts[1]["text"] != "root answer" {
		t.Errorf("root parts = %v", rootMsg.parts)
	}

	// Follow-up question: text then the image as a file part; keeps the client id.
	question := got[1]
	if question.clientMessageID == nil || *question.clientMessageID != clientRequest {
		t.Errorf("question client id = %v, want %s", question.clientMessageID, clientRequest)
	}
	if len(question.parts) != 2 || question.parts[0]["text"] != "what is this?" ||
		question.parts[1]["type"] != "file" || question.parts[1]["mediaType"] != "image/png" ||
		!strings.Contains(question.parts[1]["url"].(string), resourceID.String()) {
		t.Errorf("question parts = %v", question.parts)
	}
	if got[2].id != follow || got[2].parts[0]["text"] != "follow answer" {
		t.Errorf("follow answer = %+v", got[2])
	}

	// A pending legacy row was cut off mid-generation: interrupted, no parts.
	if got[3].parts[0]["text"] != "still there?" {
		t.Errorf("pending question parts = %v", got[3].parts)
	}
	if got[4].id != pending || got[4].status != "interrupted" || len(got[4].parts) != 0 {
		t.Errorf("pending answer = %+v, want interrupted with no parts", got[4])
	}
}
