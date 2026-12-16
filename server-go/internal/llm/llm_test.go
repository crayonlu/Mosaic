package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// A recorded-style OpenAI-compatible stream: reasoning_content (provider
// extension), split content with a multi-byte emoji, and two tool calls whose
// arguments arrive in fragments keyed by index.
var fixtureChunks = []string{
	`{"choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"先想"}}]}`,
	`{"choices":[{"index":0,"delta":{"reasoning_content":"一想。"}}]}`,
	`{"choices":[{"index":0,"delta":{"content":"我来查"}}]}`,
	`{"choices":[{"index":0,"delta":{"content":"一下😀"}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"search_memos","arguments":""}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"query\":"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"面试\"}"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"load_skill","arguments":"{\"name\":"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"diary\"}"}}]}}]}`,
	`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
	`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}`,
}

type fakeProvider struct {
	body   map[string]any
	path   string
	auth   string
	chunks []string
	stall  time.Duration
}

func (f *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.path = r.URL.Path
	f.auth = r.Header.Get("Authorization")
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &f.body)
	w.Header().Set("Content-Type", "text/event-stream")
	for i, c := range f.chunks {
		c = strings.Replace(c, `{"choices"`,
			`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices"`, 1)
		fmt.Fprintf(w, "data: %s\n\n", c)
		w.(http.Flusher).Flush()
		if i == 0 && f.stall > 0 {
			select {
			case <-time.After(f.stall):
			case <-r.Context().Done():
				return
			}
		}
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func config(base string) domain.AIConfig {
	maxTokens := int32(4096)
	temp := 0.7
	return domain.AIConfig{
		Provider: "openai", BaseURL: base + "/v1", APIKey: "test-key", Model: "tencent/hy4-flash",
		MaxTokens: &maxTokens, Temperature: &temp,
	}
}

func TestStreamEmitsDeltasAndAccumulatesToolCalls(t *testing.T) {
	fake := &fakeProvider{chunks: fixtureChunks}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	var events []Event
	result, err := New(srv.Client()).Stream(context.Background(), Request{
		Config:       config(srv.URL),
		SystemPrompt: "you are a bot",
		Messages: []Message{
			{Role: "user", Content: []any{
				map[string]any{"type": "text", "text": "看图"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
			}},
			{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "call_0", Name: "read_memo", Arguments: `{"id":"x"}`}}},
			{Role: "tool", Content: `{"content":"memo body"}`, ToolCallID: "call_0"},
		},
		Tools: []Tool{{Name: "search_memos", Description: "Search memos", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{"query": map[string]any{"type": "string"}},
		}}},
	}, func(e Event) error {
		events = append(events, e)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if fake.path != "/v1/chat/completions" || fake.auth != "Bearer test-key" {
		t.Fatalf("path=%q auth=%q", fake.path, fake.auth)
	}
	if fake.body["stream"] != true || fake.body["max_tokens"] != float64(4096) {
		t.Fatalf("stream=%v max_tokens=%v", fake.body["stream"], fake.body["max_tokens"])
	}
	if opts, _ := fake.body["stream_options"].(map[string]any); opts["include_usage"] != true {
		t.Fatalf("stream_options=%v", fake.body["stream_options"])
	}
	msgs, _ := fake.body["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages=%d: %v", len(msgs), msgs)
	}
	user := msgs[1].(map[string]any)
	if parts, _ := user["content"].([]any); len(parts) != 2 ||
		parts[1].(map[string]any)["type"] != "image_url" {
		t.Fatalf("user content=%v", user["content"])
	}
	assistant := msgs[2].(map[string]any)
	if calls, _ := assistant["tool_calls"].([]any); len(calls) != 1 {
		t.Fatalf("assistant tool_calls=%v", assistant["tool_calls"])
	}
	if tool := msgs[3].(map[string]any); tool["role"] != "tool" || tool["tool_call_id"] != "call_0" {
		t.Fatalf("tool message=%v", tool)
	}
	if tools, _ := fake.body["tools"].([]any); len(tools) != 1 {
		t.Fatalf("tools=%v", fake.body["tools"])
	}

	if result.Reasoning != "先想一想。" || result.Text != "我来查一下😀" {
		t.Fatalf("reasoning=%q text=%q", result.Reasoning, result.Text)
	}
	if result.FinishReason != "tool_calls" || result.Usage.TotalTokens != 30 {
		t.Fatalf("finish=%q usage=%+v", result.FinishReason, result.Usage)
	}
	wantCalls := []ToolCall{
		{ID: "call_a", Name: "search_memos", Arguments: `{"query":"面试"}`},
		{ID: "call_b", Name: "load_skill", Arguments: `{"name":"diary"}`},
	}
	if len(result.ToolCalls) != 2 || result.ToolCalls[0] != wantCalls[0] || result.ToolCalls[1] != wantCalls[1] {
		t.Fatalf("tool calls=%+v", result.ToolCalls)
	}

	var summary []string
	for _, e := range events {
		switch e.Type {
		case EventReasoningDelta:
			summary = append(summary, "r:"+e.Delta)
		case EventTextDelta:
			summary = append(summary, "t:"+e.Delta)
		case EventToolCallStart:
			summary = append(summary, "start:"+e.ToolCallID+":"+e.ToolName)
		case EventToolCallDelta:
			summary = append(summary, "args:"+e.ToolCallID+":"+e.Delta)
		}
	}
	want := []string{
		"r:先想", "r:一想。", "t:我来查", "t:一下😀",
		"start:call_a:search_memos", `args:call_a:{"query":`, `args:call_a:"面试"}`,
		"start:call_b:load_skill", `args:call_b:{"name":`, `args:call_b:"diary"}`,
	}
	if strings.Join(summary, "|") != strings.Join(want, "|") {
		t.Fatalf("events:\n got %v\nwant %v", summary, want)
	}
}

func TestStreamStopsWhenEmitFails(t *testing.T) {
	srv := httptest.NewServer(&fakeProvider{chunks: fixtureChunks})
	defer srv.Close()
	stop := errors.New("client gone")
	_, err := New(srv.Client()).Stream(context.Background(), Request{
		Config: config(srv.URL), Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(Event) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatalf("err=%v, want the emit error", err)
	}
}

func TestStreamIdleTimeout(t *testing.T) {
	srv := httptest.NewServer(&fakeProvider{chunks: fixtureChunks, stall: 5 * time.Second})
	defer srv.Close()
	start := time.Now()
	_, err := New(srv.Client()).WithIdleTimeout(200*time.Millisecond).Stream(context.Background(), Request{
		Config: config(srv.URL), Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(Event) error { return nil })
	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("err=%v, want ErrIdleTimeout", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("idle timeout took %v", time.Since(start))
	}
}

func TestStreamRespectsCallerCancellation(t *testing.T) {
	srv := httptest.NewServer(&fakeProvider{chunks: fixtureChunks, stall: 5 * time.Second})
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(150*time.Millisecond, cancel)
	_, err := New(srv.Client()).Stream(ctx, Request{
		Config: config(srv.URL), Messages: []Message{{Role: "user", Content: "hi"}},
	}, func(Event) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
}
