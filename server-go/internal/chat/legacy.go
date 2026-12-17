package chat

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// These methods serve the legacy bot-reply endpoints (and the memo detail tree)
// from conversations, so older clients keep working for one release.

// legacyReplyWait is how long the legacy follow-up endpoint waits for a run,
// matching the previous synchronous behaviour. A slower run is returned as
// pending and the client polls the thread.
const legacyReplyWait = 2 * time.Minute

type legacyReply struct {
	reply    domain.BotReply
	question *Message
}

func summaryOf(bot domain.Bot) domain.BotSummary {
	return domain.BotSummary{ID: bot.ID, Name: bot.Name, AvatarURL: bot.AvatarURL}
}

func reasoningText(parts []Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p["type"] == "reasoning" {
			if s, ok := p["text"].(string); ok {
				b.WriteString(s)
			}
		}
	}
	return b.String()
}

func legacyStatus(m Message) (status, content string, errMsg *string) {
	switch m.Status {
	case StatusStreaming:
		return domain.BotReplyStatusPending, "", nil
	case StatusFailed:
		msg := "generation failed"
		if m.ErrorMessage != nil && *m.ErrorMessage != "" {
			msg = *m.ErrorMessage
		}
		return domain.BotReplyStatusFailed, "", &msg
	case StatusInterrupted:
		if text := m.Text(); text != "" {
			return domain.BotReplyStatusCompleted, text, nil
		}
		msg := "The reply was interrupted."
		return domain.BotReplyStatusFailed, "", &msg
	default:
		return domain.BotReplyStatusCompleted, m.Text(), nil
	}
}

// legacyReplies turns a conversation into the legacy reply chain: one reply per
// assistant message, carrying the user question that preceded it.
func legacyReplies(conv Conversation, msgs []Message) []legacyReply {
	var (
		out      []legacyReply
		asked    *Message
		previous *uuid.UUID
	)
	for i := range msgs {
		m := msgs[i]
		switch m.Role {
		case "user":
			asked = &msgs[i]
		case "assistant":
			reply := domain.BotReply{
				ID: m.ID, MemoID: conv.MemoID, BotID: conv.BotID, ParentReplyID: previous,
				RevisionNumber: conv.RevisionNumber, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
			}
			if asked != nil {
				question := asked.Text()
				reply.UserQuestion = &question
				reply.ClientRequestID = asked.ClientMessageID
			}
			status, content, errMsg := legacyStatus(m)
			reply.Status, reply.Content, reply.ErrorMessage = status, content, errMsg
			if status == domain.BotReplyStatusCompleted {
				if thinking := reasoningText(m.Parts); thinking != "" {
					reply.ThinkingContent = &thinking
				}
			}
			out = append(out, legacyReply{reply: reply, question: asked})
			id := m.ID
			previous = &id
			asked = nil
		}
	}
	return out
}

func legacyLatest(replies []legacyReply) uuid.UUID {
	latest := replies[0].reply.ID
	for _, r := range replies {
		if r.reply.Status == domain.BotReplyStatusCompleted {
			latest = r.reply.ID
		}
	}
	return latest
}

// legacyTree nests the chain: each reply is the child of the one before it.
func legacyTree(replies []legacyReply, bot domain.BotSummary) domain.BotReplyNode {
	latest := legacyLatest(replies)
	count := int64(len(replies))
	var child *domain.BotReplyNode
	for i := len(replies) - 1; i >= 0; i-- {
		node := domain.BotReplyNode{
			Reply: replies[i].reply, Bot: bot, Children: []domain.BotReplyNode{},
			ThreadCount: count, LatestReplyID: latest,
		}
		if child != nil {
			node.Children = []domain.BotReplyNode{*child}
		}
		child = &node
	}
	return *child
}

func (s *Service) conversationForReply(ctx context.Context, userID, replyID uuid.UUID) (Conversation, domain.Bot, []legacyReply, error) {
	conv, err := s.store.ConversationForMessage(ctx, userID, replyID)
	if errors.Is(err, domain.ErrNoRows) {
		return Conversation{}, domain.Bot{}, nil, domain.NotFound("Bot reply not found")
	}
	if err != nil {
		return Conversation{}, domain.Bot{}, nil, internal(err)
	}
	bot, err := s.bots.ByID(ctx, userID, conv.BotID)
	if errors.Is(err, domain.ErrNoRows) {
		return Conversation{}, domain.Bot{}, nil, domain.BotNotFound()
	}
	if err != nil {
		return Conversation{}, domain.Bot{}, nil, internal(err)
	}
	msgs, err := s.store.Messages(ctx, conv.ID, 0, 500)
	if err != nil {
		return Conversation{}, domain.Bot{}, nil, internal(err)
	}
	return conv, bot, legacyReplies(conv, msgs), nil
}

// GetBotReplies returns a memo's reply forest in the legacy shape.
func (s *Service) GetBotReplies(ctx context.Context, userID string, memoID uuid.UUID) ([]domain.BotReplyNode, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return nil, err
	}
	convs, err := s.store.ConversationsForMemo(ctx, uid, memoID)
	if err != nil {
		return nil, internal(err)
	}
	out := []domain.BotReplyNode{}
	for _, conv := range convs {
		bot, err := s.bots.ByID(ctx, uid, conv.BotID)
		if errors.Is(err, domain.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, internal(err)
		}
		msgs, err := s.store.Messages(ctx, conv.ID, 0, 500)
		if err != nil {
			return nil, internal(err)
		}
		if replies := legacyReplies(conv, msgs); len(replies) > 0 {
			out = append(out, legacyTree(replies, summaryOf(bot)))
		}
	}
	return out, nil
}

// GetBotThread returns the conversation a reply belongs to in the legacy shape.
func (s *Service) GetBotThread(ctx context.Context, userID string, replyID uuid.UUID) (domain.BotThread, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.BotThread{}, err
	}
	conv, bot, replies, err := s.conversationForReply(ctx, uid, replyID)
	if err != nil {
		return domain.BotThread{}, err
	}
	messages := make([]domain.BotThreadMessage, 0, len(replies)*2)
	for _, r := range replies {
		if q := r.question; q != nil {
			resources := imageResourceIDs(q.Parts)
			if resources == nil {
				resources = []uuid.UUID{}
			}
			messages = append(messages, domain.BotThreadMessage{
				ID: q.ID, Role: "user", Content: q.Text(), ResourceIDs: resources,
				ClientRequestID: q.ClientMessageID, Status: domain.BotReplyStatusCompleted, CreatedAt: q.CreatedAt,
			})
		}
		messages = append(messages, domain.BotThreadMessage{
			ID: r.reply.ID, Role: "assistant", Content: r.reply.Content,
			ThinkingContent: r.reply.ThinkingContent, ResourceIDs: []uuid.UUID{},
			ClientRequestID: r.reply.ClientRequestID, Status: r.reply.Status,
			ErrorMessage: r.reply.ErrorMessage, CreatedAt: r.reply.CreatedAt,
		})
	}
	latest := replyID
	if len(replies) > 0 {
		latest = legacyLatest(replies)
	}
	return domain.BotThread{MemoID: conv.MemoID, Bot: summaryOf(bot), Messages: messages, LatestReplyID: latest}, nil
}

// TriggerReplies starts the auto replies for a memo (memo writes and the
// legacy trigger endpoint).
func (s *Service) TriggerReplies(ctx context.Context, userID string, memoID uuid.UUID) error {
	_, err := s.TriggerAuto(ctx, userID, memoID)
	return err
}

// ReplyToBot answers a legacy follow-up through a run and waits for it like the
// previous synchronous endpoint did.
func (s *Service) ReplyToBot(
	ctx context.Context,
	userID string,
	parentReplyID uuid.UUID,
	question string,
	resourceIDs []uuid.UUID,
	clientRequestID *uuid.UUID,
) (domain.BotReplyNode, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.BotReplyNode{}, err
	}
	conv, err := s.store.ConversationForMessage(ctx, uid, parentReplyID)
	if errors.Is(err, domain.ErrNoRows) {
		return domain.BotReplyNode{}, domain.NotFound("Bot reply not found")
	}
	if err != nil {
		return domain.BotReplyNode{}, internal(err)
	}
	parts := []Part{{"type": "text", "text": question}}
	for _, id := range resourceIDs {
		parts = append(parts, Part{"type": "file", "mediaType": "image/*", "url": ResourceURL(id)})
	}
	client := uuid.NewString()
	if clientRequestID != nil {
		client = clientRequestID.String()
	}
	res, err := s.Send(ctx, userID, conv.ID, SendInput{ClientMessageID: client, Parts: parts})
	if err != nil {
		return domain.BotReplyNode{}, err
	}
	if !res.Existing {
		s.awaitRun(ctx, res.Run)
	}

	_, bot, replies, err := s.conversationForReply(context.WithoutCancel(ctx), uid, res.Assistant.ID)
	if err != nil {
		return domain.BotReplyNode{}, err
	}
	for _, r := range replies {
		if r.reply.ID == res.Assistant.ID {
			return domain.BotReplyNode{
				Reply: r.reply, Bot: summaryOf(bot), Children: []domain.BotReplyNode{},
				ThreadCount: int64(len(replies)), LatestReplyID: legacyLatest(replies),
			}, nil
		}
	}
	return domain.BotReplyNode{}, domain.NotFound("Bot reply not found")
}

func (s *Service) awaitRun(ctx context.Context, run Run) {
	deadline := time.NewTimer(legacyReplyWait)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for run.Live() {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
		}
		latest, err := s.store.RunByID(ctx, run.ID)
		if err != nil {
			return
		}
		run = latest
	}
}
