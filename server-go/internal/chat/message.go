// Package chat runs bot conversations as streamed agent runs. Messages are AI
// SDK UIMessages: an ordered list of typed parts stored as JSON. A run is one
// generation executed by a River worker; its UI Message Stream chunks go
// through the stream hub so clients can follow and resume it.
package chat

import (
	"strings"

	"github.com/google/uuid"
)

// Message statuses.
const (
	StatusStreaming   = "streaming"
	StatusCompleted   = "completed"
	StatusInterrupted = "interrupted"
	StatusFailed      = "failed"
)

// Part is one UIMessage part, e.g. {"type":"text","text":"..."}.
type Part = map[string]any

// Message is one stored conversation turn.
type Message struct {
	ID              uuid.UUID
	ConversationID  uuid.UUID
	Role            string
	Status          string
	Parts           []Part
	Metadata        map[string]any
	ClientMessageID *uuid.UUID
	ErrorMessage    *string
	CreatedAt       int64
	UpdatedAt       int64
}

// Text returns the message's text parts joined in order.
func (m Message) Text() string {
	return partsText(m.Parts)
}

func partsText(parts []Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p["type"] == "text" {
			if s, ok := p["text"].(string); ok {
				b.WriteString(s)
			}
		}
	}
	return b.String()
}
