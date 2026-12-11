package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/retry"
)

// imageDescriptionPrompt is the instruction the previous server sends with an
// uploaded image.
const imageDescriptionPrompt = "Describe this image in 1-2 sentences. " +
	"Focus on visible content and its likely context for a personal journal. " +
	"Be concise and objective."

// generateImageDescription asks the provider to describe the image, retrying
// with the previous server's policy. An empty reply counts as a failure so a
// blank description is never stored.
func (s *ResourceService) generateImageDescription(
	ctx context.Context,
	config domain.AIConfig,
	mimeType string,
	data []byte,
) (string, error) {
	var description string

	err := retry.Do(ctx, generationRetryPolicy(60*time.Second), func(attemptCtx context.Context) error {
		result, err := s.completions.Complete(attemptCtx, CompletionRequest{
			Config: config,
			// The previous server sends this call with no system prompt.
			SystemPrompt: "",
			Messages: []ChatMessage{BuildUserMessage(
				imageDescriptionPrompt,
				[]ImageInput{{MimeType: mimeType, Data: data}},
			)},
		})
		if err != nil {
			return err
		}

		trimmed := strings.TrimSpace(result.Content)
		if trimmed == "" {
			return domain.Internal(fmt.Errorf("the model returned an empty image description"))
		}
		description = trimmed
		return nil
	})
	if err != nil {
		return "", err
	}
	return description, nil
}
