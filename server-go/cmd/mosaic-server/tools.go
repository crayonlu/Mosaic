package main

import (
	"context"
	"log/slog"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/tools"
)

// toolProvider hands each chat run the bot's toolbox. A lookup failure is
// logged and the bot replies without tools rather than failing the run.
func toolProvider(svc *tools.Service) chat.ToolProvider {
	if svc == nil {
		return nil
	}
	return func(ctx context.Context, conv chat.Conversation, bot domain.Bot) (chat.Toolbox, error) {
		tb, err := svc.ForBot(ctx, conv.UserID, bot.ID)
		if err != nil {
			slog.Warn("loading bot tools", "botId", bot.ID, "err", err)
			return nil, nil
		}
		if tb == nil {
			return nil, nil
		}
		return tb, nil
	}
}
