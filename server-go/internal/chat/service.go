package chat

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

const (
	maxSendFiles     = 4
	maxSendTextRunes = 8000
	maxHistoryPage   = 100
)

// Enqueue schedules a run's job inside the transaction that creates the run and
// returns the job id.
type Enqueue func(ctx context.Context, tx pgx.Tx, runID uuid.UUID) (int64, error)

// ServiceStore is the persistence the chat service needs.
type ServiceStore interface {
	RunStore
	EnsureConversation(ctx context.Context, userID, memoID, botID uuid.UUID, revision *int32, now int64) (Conversation, error)
	ConversationByID(ctx context.Context, userID, id uuid.UUID) (Conversation, error)
	ConversationsForMemo(ctx context.Context, userID, memoID uuid.UUID) ([]Conversation, error)
	StartRun(ctx context.Context, in StartRunInput, enqueue Enqueue) (StartRunResult, error)
	RunForUser(ctx context.Context, userID, runID uuid.UUID) (Run, error)
	ConversationForMessage(ctx context.Context, userID, messageID uuid.UUID) (Conversation, error)
	ActiveRun(ctx context.Context, conversationID uuid.UUID) (Run, error)
	CancelQueuedRun(ctx context.Context, runID uuid.UUID, now int64) (bool, error)
}

// ServiceBots resolves bots and memos.
type ServiceBots interface {
	BotSource
	AutoReplyBots(ctx context.Context, userID uuid.UUID) ([]domain.Bot, error)
}

// Jobs schedules and cancels run jobs.
type Jobs interface {
	Enqueue(ctx context.Context, tx pgx.Tx, runID uuid.UUID) (int64, error)
	Cancel(ctx context.Context, jobID int64) error
}

// RiverJobs runs chat runs on River.
type RiverJobs struct {
	Client *river.Client[pgx.Tx]
}

func (j RiverJobs) Enqueue(ctx context.Context, tx pgx.Tx, runID uuid.UUID) (int64, error) {
	res, err := j.Client.InsertTx(ctx, tx, RunArgs{RunID: runID}, nil)
	if err != nil {
		return 0, err
	}
	return res.Job.ID, nil
}

func (j RiverJobs) Cancel(ctx context.Context, jobID int64) error {
	_, err := j.Client.JobCancel(ctx, jobID)
	if errors.Is(err, rivertype.ErrNotFound) {
		return nil
	}
	return err
}

// ConversationView is a conversation with its bot and latest message.
type ConversationView struct {
	Conversation
	Bot         domain.BotSummary
	LastMessage *Message
}

// SendInput is one user turn as sent by the AI SDK client.
type SendInput struct {
	ClientMessageID string
	Parts           []Part
}

// Service implements the conversation endpoints.
type Service struct {
	store ServiceStore
	bots  ServiceBots
	jobs  Jobs
	hub   Publisher
	now   func() int64

	configs interface {
		ChatConfig(ctx context.Context, userID uuid.UUID) (domain.AIConfig, error)
	}
}

// WithConfigs makes auto replies skip users without an AI configuration
// instead of creating runs that fail.
func (s *Service) WithConfigs(configs interface {
	ChatConfig(ctx context.Context, userID uuid.UUID) (domain.AIConfig, error)
}) *Service {
	s.configs = configs
	return s
}

func NewService(store ServiceStore, bots ServiceBots, jobs Jobs, hub Publisher) *Service {
	return &Service{store: store, bots: bots, jobs: jobs, hub: hub,
		now: func() int64 { return time.Now().UnixMilli() }}
}

func parseUser(userID string) (uuid.UUID, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return uuid.Nil, domain.InvalidUUID(err)
	}
	return id, nil
}

func internal(err error) error {
	var domainErr *domain.Error
	if errors.As(err, &domainErr) {
		return domainErr
	}
	return domain.Internal(err)
}

func startErr(err error) error {
	if errors.Is(err, ErrRunActive) {
		return domain.Conflict("A reply is already in progress")
	}
	return internal(err)
}

func (s *Service) conversation(ctx context.Context, userID, id uuid.UUID) (Conversation, error) {
	conv, err := s.store.ConversationByID(ctx, userID, id)
	if errors.Is(err, domain.ErrNoRows) {
		return Conversation{}, domain.NotFound("Conversation")
	}
	if err != nil {
		return Conversation{}, internal(err)
	}
	return conv, nil
}

func (s *Service) view(ctx context.Context, userID uuid.UUID, conv Conversation, bot *domain.Bot) (ConversationView, error) {
	if bot == nil {
		b, err := s.bots.ByID(ctx, userID, conv.BotID)
		if err != nil {
			return ConversationView{}, err
		}
		bot = &b
	}
	v := ConversationView{Conversation: conv,
		Bot: domain.BotSummary{ID: bot.ID, Name: bot.Name, AvatarURL: bot.AvatarURL}}
	last, err := s.store.Messages(ctx, conv.ID, 0, 1)
	if err != nil {
		return ConversationView{}, err
	}
	if len(last) > 0 {
		v.LastMessage = &last[0]
	}
	return v, nil
}

// OpenConversation returns the conversation with a bot about the memo's
// current revision, creating it when needed.
func (s *Service) OpenConversation(ctx context.Context, userID string, memoID, botID uuid.UUID) (ConversationView, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return ConversationView{}, err
	}
	memo, err := s.bots.MemoForBot(ctx, uid, memoID)
	if errors.Is(err, domain.ErrNoRows) {
		return ConversationView{}, domain.MemoNotFound()
	}
	if err != nil {
		return ConversationView{}, internal(err)
	}
	bot, err := s.bots.ByID(ctx, uid, botID)
	if errors.Is(err, domain.ErrNoRows) {
		return ConversationView{}, domain.BotNotFound()
	}
	if err != nil {
		return ConversationView{}, internal(err)
	}
	revision := memo.RevisionCount
	conv, err := s.store.EnsureConversation(ctx, uid, memoID, botID, &revision, s.now())
	if err != nil {
		return ConversationView{}, internal(err)
	}
	v, err := s.view(ctx, uid, conv, &bot)
	return v, internalOrNil(err)
}

func internalOrNil(err error) error {
	if err == nil {
		return nil
	}
	return internal(err)
}

// Conversations lists a memo's conversations with their bots.
func (s *Service) Conversations(ctx context.Context, userID string, memoID uuid.UUID) ([]ConversationView, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return nil, err
	}
	convs, err := s.store.ConversationsForMemo(ctx, uid, memoID)
	if err != nil {
		return nil, internal(err)
	}
	out := make([]ConversationView, 0, len(convs))
	for _, c := range convs {
		v, err := s.view(ctx, uid, c, nil)
		if errors.Is(err, domain.ErrNoRows) {
			continue // the bot was deleted
		}
		if err != nil {
			return nil, internal(err)
		}
		out = append(out, v)
	}
	return out, nil
}

// History returns up to limit messages created before beforeMs, oldest first.
func (s *Service) History(ctx context.Context, userID string, convID uuid.UUID, beforeMs int64, limit int) ([]Message, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return nil, err
	}
	if _, err := s.conversation(ctx, uid, convID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxHistoryPage {
		limit = maxHistoryPage
	}
	msgs, err := s.store.Messages(ctx, convID, beforeMs, limit)
	return msgs, internalOrNil(err)
}

// ActiveRun returns the conversation's live run, if any.
func (s *Service) ActiveRun(ctx context.Context, userID string, convID uuid.UUID) (Run, bool, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return Run{}, false, err
	}
	if _, err := s.conversation(ctx, uid, convID); err != nil {
		return Run{}, false, err
	}
	run, err := s.store.ActiveRun(ctx, convID)
	if errors.Is(err, domain.ErrNoRows) {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, internal(err)
	}
	return run, true, nil
}

// Send stores a user turn and starts its run. Sending the same client message
// again returns the run it already started.
func (s *Service) Send(ctx context.Context, userID string, convID uuid.UUID, in SendInput) (StartRunResult, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return StartRunResult{}, err
	}
	conv, err := s.conversation(ctx, uid, convID)
	if err != nil {
		return StartRunResult{}, err
	}
	parts, err := normalizeUserParts(in.Parts)
	if err != nil {
		return StartRunResult{}, err
	}
	res, err := s.store.StartRun(ctx, StartRunInput{
		ConversationID: conv.ID,
		Trigger:        TriggerUser,
		UserMessage: &Message{ID: uuid.New(), ClientMessageID: clientMessageUUID(conv.ID, in.ClientMessageID),
			Parts: parts},
		AssistantMessageID: uuid.New(),
		Now:                s.now(),
	}, s.jobs.Enqueue)
	if err != nil {
		return StartRunResult{}, startErr(err)
	}
	return res, nil
}

// Regenerate replaces the latest answer with a new run. The replaced answer is
// kept but hidden from history.
func (s *Service) Regenerate(ctx context.Context, userID string, convID uuid.UUID) (StartRunResult, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return StartRunResult{}, err
	}
	conv, err := s.conversation(ctx, uid, convID)
	if err != nil {
		return StartRunResult{}, err
	}
	msgs, err := s.store.Messages(ctx, conv.ID, 0, 500)
	if err != nil {
		return StartRunResult{}, internal(err)
	}
	var (
		replaced *uuid.UUID
		parent   *uuid.UUID
	)
	for i := len(msgs) - 1; i >= 0 && replaced == nil; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		id := msgs[i].ID
		replaced = &id
		for j := i - 1; j >= 0; j-- {
			if msgs[j].Role == "user" {
				userID := msgs[j].ID
				parent = &userID
				break
			}
		}
	}
	if replaced == nil {
		return StartRunResult{}, domain.InvalidInput("Nothing to regenerate")
	}
	res, err := s.store.StartRun(ctx, StartRunInput{
		ConversationID:     conv.ID,
		Trigger:            TriggerRegenerate,
		AssistantMessageID: uuid.New(),
		ParentMessageID:    parent,
		SupersedeMessageID: replaced,
		Now:                s.now(),
	}, s.jobs.Enqueue)
	if err != nil {
		return StartRunResult{}, startErr(err)
	}
	return res, nil
}

// Cancel stops a run. Stopping a run that already ended is a no-op.
func (s *Service) Cancel(ctx context.Context, userID string, runID uuid.UUID) error {
	uid, err := parseUser(userID)
	if err != nil {
		return err
	}
	run, err := s.store.RunForUser(ctx, uid, runID)
	if errors.Is(err, domain.ErrNoRows) {
		return domain.NotFound("Run")
	}
	if err != nil {
		return internal(err)
	}
	if !run.Live() {
		return nil
	}
	if run.RiverJobID != nil {
		if err := s.jobs.Cancel(ctx, *run.RiverJobID); err != nil {
			return internal(err)
		}
	}
	if run.Status != RunQueued {
		return nil // the worker sees the cancellation and ends the run
	}
	ok, err := s.store.CancelQueuedRun(ctx, run.ID, s.now())
	if err != nil {
		return internal(err)
	}
	if ok {
		bg := context.WithoutCancel(ctx)
		_, _ = s.hub.Publish(bg, run.ID, map[string]any{"type": "start", "messageId": run.AssistantMessageID.String()})
		_, _ = s.hub.Publish(bg, run.ID, map[string]any{"type": "abort", "reason": "stopped by user"})
		_ = s.hub.Finish(bg, run.ID)
		if conv, err := s.store.ConversationForRun(bg, run.ID); err == nil {
			event := map[string]any{"type": "run.updated", "runId": run.ID.String(),
				"conversationId": conv.ID.String(), "memoId": conv.MemoID.String(),
				"botId": conv.BotID.String(), "trigger": run.Trigger, "status": RunCancelled}
			_ = s.hub.Broadcast(stream.UserTopic(conv.UserID), event)
			_ = s.hub.Broadcast(stream.AdminTopic, event)
		}
	}
	return nil
}

// TriggerAuto starts an auto reply from every auto-reply bot that has not yet
// answered the memo's current revision. It returns how many runs started.
func (s *Service) TriggerAuto(ctx context.Context, userID string, memoID uuid.UUID) (int, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return 0, err
	}
	if s.configs != nil {
		if _, err := s.configs.ChatConfig(ctx, uid); err != nil {
			return 0, internal(err)
		}
	}
	memo, err := s.bots.MemoForBot(ctx, uid, memoID)
	if errors.Is(err, domain.ErrNoRows) {
		return 0, domain.MemoNotFound()
	}
	if err != nil {
		return 0, internal(err)
	}
	bots, err := s.bots.AutoReplyBots(ctx, uid)
	if err != nil {
		return 0, internal(err)
	}
	started := 0
	for _, bot := range bots {
		revision := memo.RevisionCount
		now := s.now()
		conv, err := s.store.EnsureConversation(ctx, uid, memo.ID, bot.ID, &revision, now)
		if err != nil {
			return started, internal(err)
		}
		existing, err := s.store.Messages(ctx, conv.ID, 0, 1)
		if err != nil {
			return started, internal(err)
		}
		if len(existing) > 0 {
			continue
		}
		_, err = s.store.StartRun(ctx, StartRunInput{
			ConversationID: conv.ID, Trigger: TriggerAuto, AssistantMessageID: uuid.New(), Now: now,
		}, s.jobs.Enqueue)
		if errors.Is(err, ErrRunActive) {
			continue
		}
		if err != nil {
			return started, internal(err)
		}
		started++
	}
	return started, nil
}

// clientMessageUUID turns the client's message id into the idempotency key. AI
// SDK ids are not UUIDs, so they are hashed into one scoped to the conversation.
func clientMessageUUID(conversationID uuid.UUID, raw string) *uuid.UUID {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if id, err := uuid.Parse(raw); err == nil {
		return &id
	}
	id := uuid.NewSHA1(conversationID, []byte(raw))
	return &id
}

// normalizeUserParts keeps one text part and the image attachments, which must
// be uploaded resources.
func normalizeUserParts(parts []Part) ([]Part, error) {
	var text strings.Builder
	files := []Part{}
	for _, p := range parts {
		switch p["type"] {
		case "text":
			if s, ok := p["text"].(string); ok {
				text.WriteString(s)
			}
		case "file":
			media, _ := p["mediaType"].(string)
			if !strings.HasPrefix(media, "image/") {
				return nil, domain.InvalidInput("Only image attachments are supported")
			}
			id, ok := ResourceIDFromURL(p["url"])
			if !ok {
				return nil, domain.InvalidInput("Attachments must be uploaded first")
			}
			file := Part{"type": "file", "mediaType": media, "url": ResourceURL(id)}
			if name, ok := p["filename"].(string); ok && name != "" {
				file["filename"] = name
			}
			files = append(files, file)
		}
	}
	if len(files) > maxSendFiles {
		return nil, domain.InvalidInput("Maximum 4 images allowed")
	}
	t := strings.TrimSpace(text.String())
	if t == "" && len(files) == 0 {
		return nil, domain.InvalidInput("Message is empty")
	}
	if utf8.RuneCountInString(t) > maxSendTextRunes {
		return nil, domain.InvalidInput("Message is too long")
	}
	out := make([]Part, 0, len(files)+1)
	if t != "" {
		out = append(out, Part{"type": "text", "text": t})
	}
	return append(out, files...), nil
}
