package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
)

func collect() (*Assembler, *[]map[string]any) {
	var chunks []map[string]any
	return NewAssembler(func(c map[string]any) error {
		chunks = append(chunks, c)
		return nil
	}), &chunks
}

func types(chunks []map[string]any) string {
	out := make([]string, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, c["type"].(string))
	}
	return strings.Join(out, ",")
}

func TestAssemblerMapsEventsToChunksAndParts(t *testing.T) {
	a, chunks := collect()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.Start("msg-1", map[string]any{"botId": "b"}))
	must(a.StartStep())
	for _, e := range []llm.Event{
		{Type: llm.EventReasoningDelta, Delta: "先想"},
		{Type: llm.EventReasoningDelta, Delta: "一想"},
		{Type: llm.EventTextDelta, Delta: "我查"},
		{Type: llm.EventTextDelta, Delta: "一下"},
		{Type: llm.EventToolCallStart, ToolCallID: "c1", ToolName: "search_memos"},
		{Type: llm.EventToolCallDelta, ToolCallID: "c1", Delta: `{"query":`},
		{Type: llm.EventToolCallDelta, ToolCallID: "c1", Delta: `"面试"}`},
	} {
		must(a.Event(e))
	}
	input, ok, err := a.ToolInput(llm.ToolCall{ID: "c1", Name: "search_memos", Arguments: `{"query":"面试"}`})
	must(err)
	if !ok || input.(map[string]any)["query"] != "面试" {
		t.Fatalf("input = %v ok=%v", input, ok)
	}
	must(a.ToolOutput("c1", map[string]any{"count": 2}))
	must(a.FinishStep())
	must(a.StartStep())
	must(a.Event(llm.Event{Type: llm.EventTextDelta, Delta: "找到两条"}))
	must(a.FinishStep())
	must(a.Finish("stop", nil))

	want := "start,start-step,reasoning-start,reasoning-delta,reasoning-delta,reasoning-end," +
		"text-start,text-delta,text-delta,text-end,tool-input-start,tool-input-delta,tool-input-delta," +
		"tool-input-available,tool-output-available,finish-step,start-step,text-start,text-delta," +
		"text-end,finish-step,finish"
	if got := types(*chunks); got != want {
		t.Fatalf("chunks:\n got %s\nwant %s", got, want)
	}
	first := (*chunks)[0]
	if first["messageId"] != "msg-1" || first["messageMetadata"] == nil {
		t.Fatalf("start chunk = %v", first)
	}
	// Ids pair start/delta/end of the same part and differ between parts.
	if (*chunks)[2]["id"] != (*chunks)[5]["id"] || (*chunks)[6]["id"] == (*chunks)[2]["id"] {
		t.Fatalf("part ids do not pair up: %v", *chunks)
	}
	if (*chunks)[10]["dynamic"] != true {
		t.Fatalf("tool chunk is not dynamic: %v", (*chunks)[10])
	}
	if last := (*chunks)[len(*chunks)-1]; last["finishReason"] != "stop" {
		t.Fatalf("finish = %v", last)
	}

	parts := a.Parts()
	var kinds []string
	for _, p := range parts {
		kinds = append(kinds, p["type"].(string))
	}
	if strings.Join(kinds, ",") != "step-start,reasoning,text,dynamic-tool,step-start,text" {
		t.Fatalf("parts = %v", kinds)
	}
	if parts[1]["text"] != "先想一想" || parts[2]["text"] != "我查一下" || parts[2]["state"] != "done" {
		t.Fatalf("reasoning/text parts = %v %v", parts[1], parts[2])
	}
	if parts[3]["state"] != "output-available" || parts[3]["toolName"] != "search_memos" {
		t.Fatalf("tool part = %v", parts[3])
	}
	if a.Text() != "我查一下找到两条" {
		t.Fatalf("text = %q", a.Text())
	}
	// Parts must be JSON-serialisable for storage.
	if _, err := json.Marshal(parts); err != nil {
		t.Fatal(err)
	}
}

func TestAssemblerInvalidToolArgumentsAndAbort(t *testing.T) {
	a, chunks := collect()
	_ = a.StartStep()
	_ = a.Event(llm.Event{Type: llm.EventToolCallStart, ToolCallID: "bad", ToolName: "x"})
	_, ok, err := a.ToolInput(llm.ToolCall{ID: "bad", Name: "x", Arguments: `{"oops`})
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v, want invalid arguments reported", ok, err)
	}
	_ = a.Event(llm.Event{Type: llm.EventToolCallStart, ToolCallID: "pending", ToolName: "y"})
	_ = a.Event(llm.Event{Type: llm.EventTextDelta, Delta: "partial"})
	if err := a.Abort("user stopped"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(types(*chunks), "tool-input-error,tool-input-start,text-start,text-delta,text-end,abort") {
		t.Fatalf("chunks = %s", types(*chunks))
	}
	for _, p := range a.Parts() {
		if p["type"] == "dynamic-tool" && p["state"] != "output-error" {
			t.Fatalf("tool part left without outcome: %v", p)
		}
	}
	if a.Text() != "partial" {
		t.Fatalf("partial text lost: %q", a.Text())
	}
}

func TestFinishReasonMapping(t *testing.T) {
	for in, want := range map[string]string{
		"stop": "stop", "": "stop", "length": "length", "tool_calls": "tool-calls",
		"content_filter": "content-filter", "weird": "other",
	} {
		if got := FinishReason(in); got != want {
			t.Errorf("FinishReason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestModelMessagesRebuildsTurnsToolStepsAndImages(t *testing.T) {
	img := uuid.New()
	var requested []uuid.UUID
	load := func(ids []uuid.UUID, limit int) ([]service.ImageInput, error) {
		requested = append(requested, ids...)
		out := make([]service.ImageInput, 0, len(ids))
		for range ids[:min(len(ids), limit)] {
			out = append(out, service.ImageInput{MimeType: "image/png", Data: []byte{1}})
		}
		return out, nil
	}
	msgs := []Message{
		{Role: "assistant", Parts: []Part{
			{"type": "reasoning", "text": "hidden"}, {"type": "text", "text": "root answer"},
		}},
		{Role: "user", Parts: []Part{
			{"type": "text", "text": "看图"},
			{"type": "file", "mediaType": "image/png", "url": "https://h.example" + ResourceURL(img)},
		}},
		{Role: "assistant", Parts: []Part{
			{"type": "step-start"},
			{"type": "text", "text": "查一下"},
			{"type": "dynamic-tool", "toolName": "search_memos", "toolCallId": "c1",
				"state": "output-available", "input": map[string]any{"q": "x"}, "output": map[string]any{"n": 1}},
			{"type": "dynamic-tool", "toolName": "broken", "toolCallId": "c2", "state": "input-streaming"},
			{"type": "step-start"},
			{"type": "text", "text": "找到了"},
		}},
		{Role: "assistant", Status: StatusFailed}, // no content: skipped
	}
	out, err := ModelMessages(msgs, 8, 4, load)
	if err != nil {
		t.Fatal(err)
	}
	var roles []string
	for _, m := range out {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, ",") != "assistant,user,assistant,tool,assistant" {
		t.Fatalf("roles = %v", roles)
	}
	if out[0].Content != "root answer" {
		t.Fatalf("reasoning leaked or text lost: %v", out[0].Content)
	}
	if parts, ok := out[1].Content.([]any); !ok || len(parts) != 2 || len(requested) != 1 || requested[0] != img {
		t.Fatalf("user turn = %v requested=%v", out[1].Content, requested)
	}
	if len(out[2].ToolCalls) != 1 || out[2].ToolCalls[0].Arguments != `{"q":"x"}` || out[2].Content != "查一下" {
		t.Fatalf("tool step = %+v", out[2])
	}
	if out[3].ToolCallID != "c1" || out[3].Content != `{"n":1}` {
		t.Fatalf("tool result = %+v", out[3])
	}
	if out[4].Content != "找到了" || len(out[4].ToolCalls) != 0 {
		t.Fatalf("second step = %+v", out[4])
	}
}

func TestResourceIDFromURL(t *testing.T) {
	id := uuid.New()
	for _, raw := range []string{ResourceURL(id), "https://m.example" + ResourceURL(id)} {
		if got, ok := ResourceIDFromURL(raw); !ok || got != id {
			t.Errorf("ResourceIDFromURL(%q) = %v %v", raw, got, ok)
		}
	}
	if _, ok := ResourceIDFromURL("data:image/png;base64,AAA"); ok {
		t.Error("data URL parsed as a resource")
	}
}
