package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// LegacyBotReplies serves the bot-reply endpoints older clients use. The chat
// service implements it over conversations; the bot service implements it over
// the legacy bot_replies table.
type LegacyBotReplies interface {
	GetBotReplies(ctx context.Context, userID string, memoID uuid.UUID) ([]domain.BotReplyNode, error)
	GetBotThread(ctx context.Context, userID string, replyID uuid.UUID) (domain.BotThread, error)
	TriggerReplies(ctx context.Context, userID string, memoID uuid.UUID) error
	ReplyToBot(
		ctx context.Context,
		userID string,
		parentReplyID uuid.UUID,
		question string,
		resourceIDs []uuid.UUID,
		clientRequestID *uuid.UUID,
	) (domain.BotReplyNode, error)
}
