// Package llm streams chat completions from OpenAI-compatible providers and
// reports them as provider-neutral events: text, reasoning and tool-call deltas.
// It knows nothing about the UI stream protocol; the chat package maps events
// to UI Message Stream chunks.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const (
	defaultMaxTokens   = 2048
	defaultIdleTimeout = 90 * time.Second
)

// ErrIdleTimeout reports that the provider sent nothing for longer than the
// idle timeout while a stream was open.
var ErrIdleTimeout = errors.New("llm: provider stream went idle")

// Message is one conversation turn. Content is a string or a slice of content
// parts in the chat-completions shape ({"type":"text"} / {"type":"image_url"}),
// which is what service.BuildUserMessage produces.
type Message struct {
	Role       string
	Content    any
	ToolCalls  []ToolCall // assistant turns that called tools
	ToolCallID string     // tool turns: the call this result answers
}

// ToolCall is one function call the model made.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Tool is a function the model may call. Parameters is a JSON Schema object.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// Request is one streamed completion.
type Request struct {
	Config       domain.AIConfig
	SystemPrompt string
	Messages     []Message
	Model        string // overrides Config.Model when set
	Tools        []Tool
}

// EventType names what an Event carries.
type EventType int

const (
	EventTextDelta EventType = iota + 1
	EventReasoningDelta
	EventToolCallStart // ToolCallID and ToolName are set
	EventToolCallDelta // ToolCallID and Delta (an arguments fragment) are set
)

// Event is one incremental piece of a streamed completion.
type Event struct {
	Type       EventType
	Delta      string
	ToolCallID string
	ToolName   string
}

// Usage is the token accounting the provider reported, when it did.
type Usage struct {
	PromptTokens     int64 `json:"promptTokens"`
	CompletionTokens int64 `json:"completionTokens"`
	TotalTokens      int64 `json:"totalTokens"`
}

// Result is the complete answer of one streamed call.
type Result struct {
	Text         string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        Usage
}

// Client streams completions. A provider client is built per call because the
// base URL, key and model are per-user.
type Client struct {
	http        *http.Client
	idleTimeout time.Duration
}

// New returns a client. httpClient must not set an overall Timeout: streams are
// long-lived and bounded by the idle timeout instead.
func New(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{http: httpClient, idleTimeout: defaultIdleTimeout}
}

// WithIdleTimeout returns a copy that gives up when the provider is silent for d.
func (c *Client) WithIdleTimeout(d time.Duration) *Client {
	clone := *c
	clone.idleTimeout = d
	return &clone
}

// Stream runs one completion, calling emit for every delta in arrival order. An
// error from emit aborts the stream and is returned.
func (c *Client) Stream(ctx context.Context, req Request, emit func(Event) error) (Result, error) {
	if strings.TrimSpace(req.Config.BaseURL) == "" || strings.TrimSpace(req.Config.APIKey) == "" {
		return Result{}, domain.InvalidInput("AI configuration is incomplete")
	}
	model := req.Config.Model
	if strings.TrimSpace(req.Model) != "" {
		model = req.Model
	}
	if strings.TrimSpace(model) == "" {
		return Result{}, domain.InvalidInput("AI model is not set")
	}

	params, err := buildParams(req, model)
	if err != nil {
		return Result{}, err
	}

	client := openai.NewClient(
		option.WithBaseURL(strings.TrimRight(req.Config.BaseURL, "/")+"/"),
		option.WithAPIKey(req.Config.APIKey),
		option.WithHTTPClient(c.http),
		option.WithMaxRetries(1),
	)

	streamCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(c.idleTimeout, func() { cancel(ErrIdleTimeout) })
	defer idle.Stop()

	stream := client.Chat.Completions.NewStreaming(streamCtx, params)
	defer stream.Close()

	var (
		acc       openai.ChatCompletionAccumulator
		text      strings.Builder
		reasoning strings.Builder
		callIDs   = map[int64]string{}
	)
	for stream.Next() {
		idle.Reset(c.idleTimeout)
		chunk := stream.Current()
		acc.AddChunk(chunk)
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta

		if r := reasoningDelta(delta.RawJSON()); r != "" {
			reasoning.WriteString(r)
			if err := emit(Event{Type: EventReasoningDelta, Delta: r}); err != nil {
				return Result{}, err
			}
		}
		if delta.Content != "" {
			text.WriteString(delta.Content)
			if err := emit(Event{Type: EventTextDelta, Delta: delta.Content}); err != nil {
				return Result{}, err
			}
		}
		for _, tc := range delta.ToolCalls {
			id, known := callIDs[tc.Index]
			if !known {
				id = tc.ID
				if id == "" {
					id = fmt.Sprintf("call_%d", tc.Index)
				}
				callIDs[tc.Index] = id
				if err := emit(Event{Type: EventToolCallStart, ToolCallID: id, ToolName: tc.Function.Name}); err != nil {
					return Result{}, err
				}
			}
			if tc.Function.Arguments != "" {
				if err := emit(Event{Type: EventToolCallDelta, ToolCallID: id, Delta: tc.Function.Arguments}); err != nil {
					return Result{}, err
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		if cause := context.Cause(streamCtx); errors.Is(cause, ErrIdleTimeout) {
			return Result{}, ErrIdleTimeout
		}
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, domain.Internal(fmt.Errorf("ai stream failed: %w", err))
	}

	result := Result{
		Text:      text.String(),
		Reasoning: reasoning.String(),
		Usage: Usage{
			PromptTokens:     acc.Usage.PromptTokens,
			CompletionTokens: acc.Usage.CompletionTokens,
			TotalTokens:      acc.Usage.TotalTokens,
		},
	}
	if len(acc.Choices) > 0 {
		choice := acc.Choices[0]
		result.FinishReason = string(choice.FinishReason)
		for i, call := range choice.Message.ToolCalls {
			id := call.ID
			if id == "" {
				id = callIDs[int64(i)]
			}
			result.ToolCalls = append(result.ToolCalls, ToolCall{
				ID: id, Name: call.Function.Name, Arguments: call.Function.Arguments,
			})
		}
	}
	return result, nil
}

// reasoningDelta reads the provider-extension reasoning field. openai-go keeps
// unknown fields in ExtraFields but marks them invalid, so parse the raw delta.
func reasoningDelta(raw string) string {
	if raw == "" || (!strings.Contains(raw, `"reasoning_content"`) && !strings.Contains(raw, `"reasoning"`)) {
		return ""
	}
	var ext struct {
		ReasoningContent string `json:"reasoning_content"`
		Reasoning        string `json:"reasoning"`
	}
	if err := json.Unmarshal([]byte(raw), &ext); err != nil {
		return ""
	}
	if ext.ReasoningContent != "" {
		return ext.ReasoningContent
	}
	return ext.Reasoning
}

func buildParams(req Request, model string) (openai.ChatCompletionNewParams, error) {
	messages := make([]openai.ChatCompletionMessageParamUnion, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		messages = append(messages, openai.SystemMessage(req.SystemPrompt))
	}
	for i, m := range req.Messages {
		converted, err := convertMessage(m)
		if err != nil {
			return openai.ChatCompletionNewParams{}, fmt.Errorf("message %d: %w", i, err)
		}
		messages = append(messages, converted)
	}

	params := openai.ChatCompletionNewParams{
		Model:         model,
		Messages:      messages,
		StreamOptions: openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)},
	}
	maxTokens := int64(defaultMaxTokens)
	if req.Config.MaxTokens != nil && *req.Config.MaxTokens > 0 {
		maxTokens = int64(*req.Config.MaxTokens)
	}
	params.MaxTokens = openai.Int(maxTokens)
	if req.Config.Temperature != nil {
		params.Temperature = openai.Float(*req.Config.Temperature)
	}
	for _, tool := range req.Tools {
		def := shared.FunctionDefinitionParam{
			Name:       tool.Name,
			Parameters: shared.FunctionParameters(tool.Parameters),
		}
		if tool.Description != "" {
			def.Description = openai.String(tool.Description)
		}
		params.Tools = append(params.Tools, openai.ChatCompletionFunctionTool(def))
	}
	return params, nil
}

func convertMessage(m Message) (openai.ChatCompletionMessageParamUnion, error) {
	switch m.Role {
	case "system":
		text, err := plainText(m.Content)
		if err != nil {
			return openai.ChatCompletionMessageParamUnion{}, err
		}
		return openai.SystemMessage(text), nil
	case "user":
		if s, ok := m.Content.(string); ok {
			return openai.UserMessage(s), nil
		}
		parts, err := userParts(m.Content)
		if err != nil {
			return openai.ChatCompletionMessageParamUnion{}, err
		}
		return openai.UserMessage(parts), nil
	case "assistant":
		text, err := plainText(m.Content)
		if err != nil {
			return openai.ChatCompletionMessageParamUnion{}, err
		}
		if len(m.ToolCalls) == 0 {
			return openai.AssistantMessage(text), nil
		}
		assistant := openai.ChatCompletionAssistantMessageParam{}
		if text != "" {
			assistant.Content.OfString = openai.String(text)
		}
		for _, call := range m.ToolCalls {
			assistant.ToolCalls = append(assistant.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
					ID: call.ID,
					Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
						Name: call.Name, Arguments: call.Arguments,
					},
				},
			})
		}
		return openai.ChatCompletionMessageParamUnion{OfAssistant: &assistant}, nil
	case "tool":
		text, err := plainText(m.Content)
		if err != nil {
			return openai.ChatCompletionMessageParamUnion{}, err
		}
		return openai.ToolMessage(text, m.ToolCallID), nil
	default:
		return openai.ChatCompletionMessageParamUnion{}, fmt.Errorf("unknown role %q", m.Role)
	}
}

// plainText flattens string or text-part content for roles that only take text.
func plainText(content any) (string, error) {
	switch v := content.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case []any:
		var b strings.Builder
		for _, raw := range v {
			if part, ok := raw.(map[string]any); ok && part["type"] == "text" {
				if s, ok := part["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String(), nil
	default:
		return "", fmt.Errorf("unsupported content type %T", content)
	}
}

func userParts(content any) ([]openai.ChatCompletionContentPartUnionParam, error) {
	raw, ok := content.([]any)
	if !ok {
		return nil, fmt.Errorf("unsupported user content type %T", content)
	}
	parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(raw))
	for _, item := range raw {
		part, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("unsupported content part %T", item)
		}
		switch part["type"] {
		case "text":
			text, _ := part["text"].(string)
			parts = append(parts, openai.TextContentPart(text))
		case "image_url":
			image, _ := part["image_url"].(map[string]any)
			url, _ := image["url"].(string)
			if url == "" {
				return nil, errors.New("image part without url")
			}
			parts = append(parts, openai.ImageContentPart(
				openai.ChatCompletionContentPartImageImageURLParam{URL: url}))
		default:
			return nil, fmt.Errorf("unsupported content part type %v", part["type"])
		}
	}
	return parts, nil
}
