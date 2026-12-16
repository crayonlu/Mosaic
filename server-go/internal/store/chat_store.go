package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const conversationColumns = `id, user_id, memo_id, bot_id, revision_number, title,
	active_run_id, last_message_at, created_at, updated_at`

const conversationColumnsC = `c.id, c.user_id, c.memo_id, c.bot_id, c.revision_number, c.title,
	c.active_run_id, c.last_message_at, c.created_at, c.updated_at`

const messageColumns = `id, conversation_id, role, status, parts, metadata,
	client_message_id, error_message, created_at, updated_at`

const runColumns = `id, conversation_id, assistant_message_id, river_job_id, trigger,
	status, model, step_count, created_at, started_at, finished_at`

const runColumnsR = `r.id, r.conversation_id, r.assistant_message_id, r.river_job_id, r.trigger,
	r.status, r.model, r.step_count, r.created_at, r.started_at, r.finished_at`

// Enqueue schedules a run's job inside the transaction that creates the run.
type Enqueue = chat.Enqueue

var _ chat.ServiceStore = (*ChatStore)(nil)

// ChatStore persists conversations, UIMessages and runs.
type ChatStore struct {
	pool *pgxpool.Pool
}

func NewChatStore(pool *pgxpool.Pool) *ChatStore {
	return &ChatStore{pool: pool}
}

func scanConversation(row pgx.Row) (chat.Conversation, error) {
	var c chat.Conversation
	err := row.Scan(&c.ID, &c.UserID, &c.MemoID, &c.BotID, &c.RevisionNumber, &c.Title,
		&c.ActiveRunID, &c.LastMessageAt, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Conversation{}, domain.ErrNoRows
	}
	return c, err
}

func scanMessage(row pgx.Row) (chat.Message, error) {
	var (
		m        chat.Message
		parts    []byte
		metadata []byte
	)
	err := row.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Status, &parts, &metadata,
		&m.ClientMessageID, &m.ErrorMessage, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Message{}, domain.ErrNoRows
	}
	if err != nil {
		return chat.Message{}, err
	}
	m.Parts = []chat.Part{}
	if len(parts) > 0 {
		if err := json.Unmarshal(parts, &m.Parts); err != nil {
			return chat.Message{}, err
		}
	}
	m.Metadata = map[string]any{}
	if len(metadata) > 0 {
		if err := json.Unmarshal(metadata, &m.Metadata); err != nil {
			return chat.Message{}, err
		}
	}
	return m, nil
}

func scanRun(row pgx.Row) (chat.Run, error) {
	var r chat.Run
	err := row.Scan(&r.ID, &r.ConversationID, &r.AssistantMessageID, &r.RiverJobID, &r.Trigger,
		&r.Status, &r.Model, &r.StepCount, &r.CreatedAt, &r.StartedAt, &r.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Run{}, domain.ErrNoRows
	}
	return r, err
}

func jsonText(v any) (string, error) {
	if v == nil {
		return "null", nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" &&
		(constraint == "" || pgErr.ConstraintName == constraint)
}

// EnsureConversation returns the conversation for (memo, bot, revision),
// creating it when missing. A conversation owned by another user is reported as
// not found.
func (s *ChatStore) EnsureConversation(
	ctx context.Context,
	userID, memoID, botID uuid.UUID,
	revision *int32,
	now int64,
) (chat.Conversation, error) {
	c, err := scanConversation(s.pool.QueryRow(ctx,
		`INSERT INTO conversations
		   (user_id, memo_id, bot_id, revision_number, last_message_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $5, $5)
		 ON CONFLICT (memo_id, bot_id, (COALESCE(revision_number, -1)))
		 DO UPDATE SET updated_at = conversations.updated_at
		 RETURNING `+conversationColumns,
		userID, memoID, botID, revision, now))
	if err != nil {
		return chat.Conversation{}, err
	}
	if c.UserID != userID {
		return chat.Conversation{}, domain.ErrNoRows
	}
	return c, nil
}

// ConversationByID returns a conversation the user owns.
func (s *ChatStore) ConversationByID(ctx context.Context, userID, id uuid.UUID) (chat.Conversation, error) {
	return scanConversation(s.pool.QueryRow(ctx,
		`SELECT `+conversationColumns+` FROM conversations WHERE id = $1 AND user_id = $2`, id, userID))
}

// ConversationForRun returns the conversation a run belongs to.
func (s *ChatStore) ConversationForRun(ctx context.Context, runID uuid.UUID) (chat.Conversation, error) {
	return scanConversation(s.pool.QueryRow(ctx,
		`SELECT `+conversationColumnsC+`
		 FROM conversations c JOIN runs r ON r.conversation_id = c.id WHERE r.id = $1`, runID))
}

// ConversationForMessage returns the user's conversation containing a message.
func (s *ChatStore) ConversationForMessage(ctx context.Context, userID, messageID uuid.UUID) (chat.Conversation, error) {
	return scanConversation(s.pool.QueryRow(ctx,
		`SELECT `+conversationColumnsC+`
		 FROM conversations c JOIN messages m ON m.conversation_id = c.id
		 WHERE m.id = $1 AND c.user_id = $2`, messageID, userID))
}

// ConversationsForMemo lists a memo's conversations, oldest first.
func (s *ChatStore) ConversationsForMemo(
	ctx context.Context,
	userID, memoID uuid.UUID,
) ([]chat.Conversation, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+conversationColumns+` FROM conversations
		 WHERE memo_id = $1 AND user_id = $2 ORDER BY created_at, id`, memoID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Messages returns up to limit messages created before beforeMs (0 means no
// bound), oldest first.
func (s *ChatStore) Messages(
	ctx context.Context,
	conversationID uuid.UUID,
	beforeMs int64,
	limit int,
) ([]chat.Message, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT * FROM (
		   SELECT `+messageColumns+` FROM messages
		   WHERE conversation_id = $1 AND ($2 = 0 OR created_at < $2)
		     AND NOT COALESCE((metadata->>'superseded')::boolean, false)
		   ORDER BY created_at DESC, id DESC LIMIT $3
		 ) recent ORDER BY created_at, id`,
		conversationID, beforeMs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []chat.Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MessageByID returns one message.
func (s *ChatStore) MessageByID(ctx context.Context, id uuid.UUID) (chat.Message, error) {
	return scanMessage(s.pool.QueryRow(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE id = $1`, id))
}

// StartRun stores the user message (if any), an empty streaming assistant
// message and a queued run, marks the run active and enqueues its job, all in
// one transaction. Re-sending a client message returns the existing run.
func (s *ChatStore) StartRun(
	ctx context.Context,
	in chat.StartRunInput,
	enqueue Enqueue,
) (chat.StartRunResult, error) {
	if in.UserMessage != nil && in.UserMessage.ClientMessageID != nil {
		if existing, ok, err := s.runForClientMessage(ctx, in.ConversationID, *in.UserMessage.ClientMessageID); err != nil || ok {
			return existing, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return chat.StartRunResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var result chat.StartRunResult
	parentID := in.ParentMessageID
	if in.SupersedeMessageID != nil {
		if _, err := tx.Exec(ctx,
			`UPDATE messages SET metadata = metadata || '{"superseded":true}'::jsonb, updated_at = $3
			 WHERE id = $1 AND conversation_id = $2`,
			*in.SupersedeMessageID, in.ConversationID, in.Now); err != nil {
			return chat.StartRunResult{}, err
		}
	}
	if in.UserMessage != nil {
		user := *in.UserMessage
		parts, err := jsonText(user.Parts)
		if err != nil {
			return chat.StartRunResult{}, err
		}
		stored, err := scanMessage(tx.QueryRow(ctx,
			`INSERT INTO messages (id, conversation_id, role, status, parts, client_message_id,
			   created_at, updated_at)
			 VALUES ($1, $2, 'user', 'completed', $3::jsonb, $4, $5, $5)
			 RETURNING `+messageColumns,
			user.ID, in.ConversationID, parts, user.ClientMessageID, in.Now))
		if isUniqueViolation(err, "messages_client_message_id_key") && user.ClientMessageID != nil {
			_ = tx.Rollback(ctx)
			existing, ok, lookupErr := s.runForClientMessage(ctx, in.ConversationID, *user.ClientMessageID)
			if lookupErr != nil || !ok {
				return chat.StartRunResult{}, errors.Join(err, lookupErr)
			}
			return existing, nil
		}
		if err != nil {
			return chat.StartRunResult{}, err
		}
		result.UserMessage = &stored
		parentID = &stored.ID
	}

	assistant, err := scanMessage(tx.QueryRow(ctx,
		`INSERT INTO messages (id, conversation_id, role, status, parent_id, created_at, updated_at)
		 VALUES ($1, $2, 'assistant', 'streaming', $3, $4, $4)
		 RETURNING `+messageColumns,
		in.AssistantMessageID, in.ConversationID, parentID, in.Now+1))
	if err != nil {
		return chat.StartRunResult{}, err
	}
	result.Assistant = assistant

	run, err := scanRun(tx.QueryRow(ctx,
		`INSERT INTO runs (conversation_id, assistant_message_id, trigger, status, model, created_at)
		 VALUES ($1, $2, $3, 'queued', $4, $5)
		 RETURNING `+runColumns,
		in.ConversationID, assistant.ID, in.Trigger, in.Model, in.Now))
	if isUniqueViolation(err, "idx_runs_one_active") {
		return chat.StartRunResult{}, chat.ErrRunActive
	}
	if err != nil {
		return chat.StartRunResult{}, err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE conversations SET active_run_id = $2, last_message_at = $3, updated_at = $3
		 WHERE id = $1`, in.ConversationID, run.ID, in.Now+1); err != nil {
		return chat.StartRunResult{}, err
	}

	if enqueue != nil {
		jobID, err := enqueue(ctx, tx, run.ID)
		if err != nil {
			return chat.StartRunResult{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE runs SET river_job_id = $2 WHERE id = $1`, run.ID, jobID); err != nil {
			return chat.StartRunResult{}, err
		}
		run.RiverJobID = &jobID
	}

	if err := tx.Commit(ctx); err != nil {
		return chat.StartRunResult{}, err
	}
	result.Run = run
	return result, nil
}

// runForClientMessage finds the run answering an already-sent client message.
func (s *ChatStore) runForClientMessage(
	ctx context.Context,
	conversationID, clientMessageID uuid.UUID,
) (chat.StartRunResult, bool, error) {
	user, err := scanMessage(s.pool.QueryRow(ctx,
		`SELECT `+messageColumns+` FROM messages WHERE client_message_id = $1`, clientMessageID))
	if errors.Is(err, domain.ErrNoRows) {
		return chat.StartRunResult{}, false, nil
	}
	if err != nil {
		return chat.StartRunResult{}, false, err
	}
	if user.ConversationID != conversationID {
		return chat.StartRunResult{}, false, domain.InvalidInput("clientMessageId belongs to another conversation")
	}
	assistant, err := scanMessage(s.pool.QueryRow(ctx,
		`SELECT `+messageColumns+` FROM messages
		 WHERE parent_id = $1 AND role = 'assistant' ORDER BY created_at DESC LIMIT 1`, user.ID))
	if err != nil {
		return chat.StartRunResult{}, false, err
	}
	run, err := scanRun(s.pool.QueryRow(ctx,
		`SELECT `+runColumns+` FROM runs WHERE assistant_message_id = $1
		 ORDER BY created_at DESC LIMIT 1`, assistant.ID))
	if err != nil {
		return chat.StartRunResult{}, false, err
	}
	return chat.StartRunResult{Run: run, UserMessage: &user, Assistant: assistant, Existing: true}, true, nil
}

// RunByID returns a run.
func (s *ChatStore) RunByID(ctx context.Context, runID uuid.UUID) (chat.Run, error) {
	return scanRun(s.pool.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE id = $1`, runID))
}

// RunForUser returns a run in a conversation the user owns.
func (s *ChatStore) RunForUser(ctx context.Context, userID, runID uuid.UUID) (chat.Run, error) {
	return scanRun(s.pool.QueryRow(ctx,
		`SELECT `+runColumnsR+`
		 FROM runs r JOIN conversations c ON c.id = r.conversation_id
		 WHERE r.id = $1 AND c.user_id = $2`, runID, userID))
}

// ActiveRun returns the conversation's queued or running run.
func (s *ChatStore) ActiveRun(ctx context.Context, conversationID uuid.UUID) (chat.Run, error) {
	return scanRun(s.pool.QueryRow(ctx,
		`SELECT `+runColumns+` FROM runs
		 WHERE conversation_id = $1 AND status IN ('queued', 'running')`, conversationID))
}

// MarkRunRunning moves a live run to running. It returns false when the run
// already ended (for example it was cancelled before the worker picked it up).
func (s *ChatStore) MarkRunRunning(ctx context.Context, runID uuid.UUID, now int64) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE runs SET status = 'running', started_at = COALESCE(started_at, $2)
		 WHERE id = $1 AND status IN ('queued', 'running')`, runID, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// CancelQueuedRun ends a run no worker has started yet. It returns false when
// the run is no longer queued; a running run is cancelled through its job.
func (s *ChatStore) CancelQueuedRun(ctx context.Context, runID uuid.UUID, now int64) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var conversationID, messageID uuid.UUID
	err = tx.QueryRow(ctx,
		`UPDATE runs SET status = 'cancelled', finished_at = $2
		 WHERE id = $1 AND status = 'queued'
		 RETURNING conversation_id, assistant_message_id`, runID, now).Scan(&conversationID, &messageID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE messages SET status = 'interrupted', updated_at = $2,
		        metadata = metadata || '{"finishReason":"abort"}'::jsonb
		 WHERE id = $1`, messageID, now); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE conversations SET active_run_id = NULL, updated_at = $3
		 WHERE id = $1 AND active_run_id = $2`, conversationID, runID, now); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// CheckpointAssistant stores the parts streamed so far, so a crash loses at
// most one checkpoint interval.
func (s *ChatStore) CheckpointAssistant(
	ctx context.Context,
	messageID uuid.UUID,
	parts []chat.Part,
	now int64,
) error {
	encoded, err := jsonText(parts)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE messages SET parts = $2::jsonb, updated_at = $3
		 WHERE id = $1 AND status = 'streaming'`, messageID, encoded, now)
	return err
}

// FinishRun stores the final assistant message and run outcome and clears the
// conversation's active run. It returns false when the run had already ended,
// in which case nothing is written.
func (s *ChatStore) FinishRun(ctx context.Context, in chat.FinishRunInput) (bool, error) {
	parts, err := jsonText(in.Parts)
	if err != nil {
		return false, err
	}
	usage, err := jsonText(in.Usage)
	if err != nil {
		return false, err
	}
	var runErr any
	if in.ErrorMessage != nil {
		runErr, _ = jsonText(map[string]string{"message": *in.ErrorMessage})
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	run, err := scanRun(tx.QueryRow(ctx,
		`UPDATE runs SET status = $2, usage = $3::jsonb, error = $4::jsonb, step_count = $5,
		        finished_at = $6, started_at = COALESCE(started_at, $6)
		 WHERE id = $1 AND status IN ('queued', 'running')
		 RETURNING `+runColumns,
		in.RunID, in.RunStatus, usage, runErr, in.StepCount, in.Now))
	if errors.Is(err, domain.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	metaPatch := "{}"
	if in.MessageMetaKey != "" {
		if metaPatch, err = jsonText(map[string]any{in.MessageMetaKey: in.MessageMetaVal}); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE messages SET parts = $2::jsonb, status = $3, error_message = $4,
		        metadata = metadata || $5::jsonb, updated_at = $6
		 WHERE id = $1`,
		run.AssistantMessageID, parts, in.MessageStatus, in.ErrorMessage, metaPatch, in.Now); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE conversations SET active_run_id = NULL, last_message_at = $3, updated_at = $3
		 WHERE id = $1 AND active_run_id = $2`,
		run.ConversationID, run.ID, in.Now); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
