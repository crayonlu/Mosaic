package chat

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
)

// ImageLoader resolves the images behind file parts. limit caps how many are
// returned.
type ImageLoader func(resourceIDs []uuid.UUID, limit int) ([]service.ImageInput, error)

// ModelMessages converts stored UIMessages into provider turns.
//
//   - Reasoning is not sent back to the provider.
//   - User file parts that point at an image resource are attached as images,
//     within maxImages across the whole history and maxPerMessage per turn.
//   - Each assistant step becomes one assistant turn (text plus tool calls)
//     followed by one tool turn per finished call.
//   - Assistant messages with no content (failed before any output) are skipped.
func ModelMessages(
	messages []Message,
	maxImages, maxPerMessage int,
	load ImageLoader,
) ([]llm.Message, error) {
	// Spend the image budget on the newest turns first, so the latest question
	// always keeps its attachments.
	allowance := make([]int, len(messages))
	remaining := maxImages
	for i := len(messages) - 1; i >= 0 && remaining > 0; i-- {
		if messages[i].Role != "user" {
			continue
		}
		n := min(len(imageResourceIDs(messages[i].Parts)), maxPerMessage, remaining)
		allowance[i] = n
		remaining -= n
	}

	out := make([]llm.Message, 0, len(messages)*2)
	for i, m := range messages {
		switch m.Role {
		case "user":
			var images []service.ImageInput
			if ids := imageResourceIDs(m.Parts); allowance[i] > 0 && load != nil {
				loaded, err := load(ids, allowance[i])
				if err != nil {
					return nil, err
				}
				images = loaded
			}
			turn := service.BuildUserMessage(m.Text(), images)
			out = append(out, llm.Message{Role: "user", Content: turn.Content})
		case "assistant":
			out = append(out, assistantTurns(m.Parts)...)
		case "system":
			if text := m.Text(); text != "" {
				out = append(out, llm.Message{Role: "system", Content: text})
			}
		}
	}
	return out, nil
}

func assistantTurns(parts []Part) []llm.Message {
	var (
		out     []llm.Message
		text    strings.Builder
		calls   []llm.ToolCall
		results []llm.Message
	)
	flush := func() {
		if text.Len() > 0 || len(calls) > 0 {
			out = append(out, llm.Message{Role: "assistant", Content: text.String(), ToolCalls: calls})
			out = append(out, results...)
		}
		text.Reset()
		calls, results = nil, nil
	}
	for _, p := range parts {
		kind, _ := p["type"].(string)
		switch {
		case kind == "step-start":
			flush()
		case kind == "text":
			if s, ok := p["text"].(string); ok {
				text.WriteString(s)
			}
		case kind == "dynamic-tool" || strings.HasPrefix(kind, "tool-"):
			call, result, ok := toolTurn(kind, p)
			if ok {
				calls = append(calls, call)
				results = append(results, result)
			}
		}
	}
	flush()
	return out
}

// toolTurn rebuilds a finished tool call and its result. Calls that never
// produced an outcome are left out, since providers reject a call without one.
func toolTurn(kind string, p Part) (llm.ToolCall, llm.Message, bool) {
	id, _ := p["toolCallId"].(string)
	name, _ := p["toolName"].(string)
	if name == "" {
		name = strings.TrimPrefix(kind, "tool-")
	}
	state, _ := p["state"].(string)
	if id == "" || (state != "output-available" && state != "output-error") {
		return llm.ToolCall{}, llm.Message{}, false
	}
	args := "{}"
	switch input := p["input"].(type) {
	case nil:
	case string:
		args = input
	default:
		if b, err := json.Marshal(input); err == nil {
			args = string(b)
		}
	}
	var content string
	if state == "output-error" {
		errText, _ := p["errorText"].(string)
		b, _ := json.Marshal(map[string]string{"error": errText})
		content = string(b)
	} else if s, ok := p["output"].(string); ok {
		content = s
	} else {
		b, _ := json.Marshal(p["output"])
		content = string(b)
	}
	return llm.ToolCall{ID: id, Name: name, Arguments: args},
		llm.Message{Role: "tool", Content: content, ToolCallID: id},
		true
}

// imageResourceIDs reads resource ids from image file parts. File parts point
// at /api/resources/{id}/download.
func imageResourceIDs(parts []Part) []uuid.UUID {
	var ids []uuid.UUID
	for _, p := range parts {
		if p["type"] != "file" {
			continue
		}
		if media, _ := p["mediaType"].(string); !strings.HasPrefix(media, "image/") {
			continue
		}
		if id, ok := ResourceIDFromURL(p["url"]); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// ResourceURL is the URL stored in a file part for an uploaded resource.
func ResourceURL(id uuid.UUID) string {
	return "/api/resources/" + id.String() + "/download"
}

// ResourceIDFromURL extracts the resource id from a ResourceURL, absolute or not.
func ResourceIDFromURL(raw any) (uuid.UUID, bool) {
	url, _ := raw.(string)
	_, rest, found := strings.Cut(url, "/api/resources/")
	if !found {
		return uuid.Nil, false
	}
	idPart, _, _ := strings.Cut(rest, "/")
	id, err := uuid.Parse(idPart)
	if err != nil {
		return uuid.Nil, false
	}
	return id, true
}
