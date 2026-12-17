package chat

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/crayonlu/mosaic/server-go/internal/llm"
)

// Emit sends one UI Message Stream chunk to clients.
type Emit func(chunk map[string]any) error

// Assembler turns provider events into AI SDK UI Message Stream chunks and, at
// the same time, builds the UIMessage parts that are persisted. Only one text or
// reasoning part is open at a time; switching kinds or starting a tool call
// closes it. Tool parts are dynamic-tool parts, since tools are resolved at run
// time (built-ins, MCP servers, skills).
type Assembler struct {
	emit    Emit
	parts   []Part
	open    string // "text", "reasoning" or ""
	openID  string
	openIdx int
	counter int
	tools   map[string]int // toolCallId -> index in parts
}

func NewAssembler(emit Emit) *Assembler {
	return &Assembler{emit: emit, tools: map[string]int{}}
}

// Start opens the assistant message.
func (a *Assembler) Start(messageID string, metadata map[string]any) error {
	chunk := map[string]any{"type": "start", "messageId": messageID}
	if len(metadata) > 0 {
		chunk["messageMetadata"] = metadata
	}
	return a.emit(chunk)
}

// StartStep begins one model call.
func (a *Assembler) StartStep() error {
	a.parts = append(a.parts, Part{"type": "step-start"})
	return a.emit(map[string]any{"type": "start-step"})
}

// Event applies one streamed provider event.
func (a *Assembler) Event(e llm.Event) error {
	switch e.Type {
	case llm.EventReasoningDelta:
		return a.delta("reasoning", e.Delta)
	case llm.EventTextDelta:
		return a.delta("text", e.Delta)
	case llm.EventToolCallStart:
		return a.startTool(e.ToolCallID, e.ToolName)
	case llm.EventToolCallDelta:
		return a.emit(map[string]any{
			"type": "tool-input-delta", "toolCallId": e.ToolCallID, "inputTextDelta": e.Delta,
		})
	}
	return nil
}

func (a *Assembler) delta(kind, text string) error {
	if text == "" {
		return nil
	}
	if a.open != kind {
		if err := a.closeOpen(); err != nil {
			return err
		}
		a.counter++
		a.open = kind
		a.openID = fmt.Sprintf("%s-%d", kind, a.counter)
		a.openIdx = len(a.parts)
		a.parts = append(a.parts, Part{"type": kind, "text": "", "state": "streaming"})
		if err := a.emit(map[string]any{"type": kind + "-start", "id": a.openID}); err != nil {
			return err
		}
	}
	part := a.parts[a.openIdx]
	part["text"] = part["text"].(string) + text
	return a.emit(map[string]any{"type": kind + "-delta", "id": a.openID, "delta": text})
}

func (a *Assembler) closeOpen() error {
	if a.open == "" {
		return nil
	}
	a.parts[a.openIdx]["state"] = "done"
	kind, id := a.open, a.openID
	a.open, a.openID = "", ""
	return a.emit(map[string]any{"type": kind + "-end", "id": id})
}

func (a *Assembler) startTool(callID, name string) error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	if _, seen := a.tools[callID]; seen {
		return nil
	}
	a.tools[callID] = len(a.parts)
	a.parts = append(a.parts, Part{
		"type": "dynamic-tool", "toolName": name, "toolCallId": callID,
		"state": "input-streaming", "input": nil,
	})
	return a.emit(map[string]any{
		"type": "tool-input-start", "toolCallId": callID, "toolName": name, "dynamic": true,
	})
}

// ToolInput finalises a call's arguments after the model call ended. It returns
// ok=false when the arguments are not valid JSON; the part is then marked as
// failed and the tool must not run.
func (a *Assembler) ToolInput(call llm.ToolCall) (input any, ok bool, err error) {
	if _, seen := a.tools[call.ID]; !seen {
		if err := a.startTool(call.ID, call.Name); err != nil {
			return nil, false, err
		}
	}
	part := a.parts[a.tools[call.ID]]
	raw := strings.TrimSpace(call.Arguments)
	if raw == "" {
		raw = "{}"
	}
	if jsonErr := json.Unmarshal([]byte(raw), &input); jsonErr != nil {
		const msg = "the model produced invalid tool arguments"
		part["state"] = "output-error"
		part["input"] = call.Arguments
		part["errorText"] = msg
		return nil, false, a.emit(map[string]any{
			"type": "tool-input-error", "toolCallId": call.ID, "toolName": call.Name,
			"input": call.Arguments, "errorText": msg, "dynamic": true,
		})
	}
	part["state"] = "input-available"
	part["input"] = input
	return input, true, a.emit(map[string]any{
		"type": "tool-input-available", "toolCallId": call.ID, "toolName": call.Name,
		"input": input, "dynamic": true,
	})
}

// ToolOutput records a successful tool result.
func (a *Assembler) ToolOutput(callID string, output any) error {
	if idx, ok := a.tools[callID]; ok {
		a.parts[idx]["state"] = "output-available"
		a.parts[idx]["output"] = output
	}
	return a.emit(map[string]any{
		"type": "tool-output-available", "toolCallId": callID, "output": output, "dynamic": true,
	})
}

// ToolError records a failed tool call.
func (a *Assembler) ToolError(callID, errorText string) error {
	if idx, ok := a.tools[callID]; ok {
		a.parts[idx]["state"] = "output-error"
		a.parts[idx]["errorText"] = errorText
	}
	return a.emit(map[string]any{
		"type": "tool-output-error", "toolCallId": callID, "errorText": errorText, "dynamic": true,
	})
}

// Data emits a custom data-* part and stores it (e.g. "memo-reference").
func (a *Assembler) Data(name string, data any) error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	a.parts = append(a.parts, Part{"type": "data-" + name, "data": data})
	return a.emit(map[string]any{"type": "data-" + name, "data": data})
}

// FinishStep ends one model call.
func (a *Assembler) FinishStep() error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	return a.emit(map[string]any{"type": "finish-step"})
}

// Finish ends the message normally.
func (a *Assembler) Finish(providerReason string, metadata map[string]any) error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	chunk := map[string]any{"type": "finish", "finishReason": FinishReason(providerReason)}
	if len(metadata) > 0 {
		chunk["messageMetadata"] = metadata
	}
	return a.emit(chunk)
}

// Abort ends a message the user stopped.
func (a *Assembler) Abort(reason string) error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	a.dropPendingTools()
	return a.emit(map[string]any{"type": "abort", "reason": reason})
}

// Fail ends a message with an error the client shows.
func (a *Assembler) Fail(errorText string) error {
	if err := a.closeOpen(); err != nil {
		return err
	}
	a.dropPendingTools()
	return a.emit(map[string]any{"type": "error", "errorText": errorText})
}

// dropPendingTools marks tool calls that never got a result as failed, so the
// stored message never has a call without an outcome.
func (a *Assembler) dropPendingTools() {
	for _, idx := range a.tools {
		state, _ := a.parts[idx]["state"].(string)
		if state == "input-streaming" || state == "input-available" {
			a.parts[idx]["state"] = "output-error"
			a.parts[idx]["errorText"] = "the tool call was interrupted"
		}
	}
}

// Parts returns the stored parts built so far. Open text keeps its streamed
// content, so a cancelled message still has what the user saw.
func (a *Assembler) Parts() []Part {
	out := make([]Part, 0, len(a.parts))
	for i, p := range a.parts {
		// A trailing step-start with nothing after it carries no content.
		if p["type"] == "step-start" && i == len(a.parts)-1 {
			continue
		}
		out = append(out, p)
	}
	return out
}

// Text returns the text produced so far.
func (a *Assembler) Text() string {
	return partsText(a.parts)
}

// FinishReason maps a chat-completions finish_reason to the AI SDK value.
func FinishReason(provider string) string {
	switch provider {
	case "stop", "":
		return "stop"
	case "length":
		return "length"
	case "tool_calls", "function_call":
		return "tool-calls"
	case "content_filter":
		return "content-filter"
	case "error":
		return "error"
	default:
		return "other"
	}
}
