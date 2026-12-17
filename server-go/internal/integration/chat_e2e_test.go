package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/httpapi"
	"github.com/crayonlu/mosaic/server-go/internal/llm"
	"github.com/crayonlu/mosaic/server-go/internal/service"
	"github.com/crayonlu/mosaic/server-go/internal/store"
	"github.com/crayonlu/mosaic/server-go/internal/stream"
)

// ---- fake OpenAI-compatible provider ----

type fakeOpenAI struct {
	slow     atomic.Bool
	requests atomic.Int32
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	_, _ = io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta string) {
		fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-model\",\"choices\":[%s]}\n\n", delta)
		w.(http.Flusher).Flush()
	}
	send(`{"index":0,"delta":{"role":"assistant","reasoning_content":"想一下"}}`)
	send(`{"index":0,"delta":{"content":"你好"}}`)
	if f.slow.Load() {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
		return
	}
	send(`{"index":0,"delta":{"content":"呀😀"}}`)
	send(`{"index":0,"delta":{},"finish_reason":"stop"}`)
	fmt.Fprint(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-model\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4,\"total_tokens\":7}}\n\n")
	fmt.Fprint(w, "data: [DONE]\n\n")
}

type e2eConfigs struct{ base string }

func (c e2eConfigs) ChatConfig(context.Context, uuid.UUID) (domain.AIConfig, error) {
	return domain.AIConfig{Provider: "openai", BaseURL: c.base + "/v1", APIKey: "k", Model: "fake-model"}, nil
}

type e2eMemory struct{}

func (e2eMemory) BuildForMemo(context.Context, domain.Memo) (domain.BotMemoryContext, error) {
	return domain.BotMemoryContext{}, nil
}

func (e2eMemory) PersistForBot(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, domain.BotMemoryContext) error {
	return nil
}

// ---- harness ----

type chatE2E struct {
	h        *harness
	base     string
	provider *fakeOpenAI
}

func newChatE2E(t *testing.T) *chatE2E {
	t.Helper()
	return newChatE2EWith(t, nil, nil)
}

// newChatE2EWith serves the model from handler when it is set, and gives the
// runner the tool provider that tools builds from the harness.
func newChatE2EWith(t *testing.T, handler http.Handler, tools func(*harness) chat.ToolProvider) *chatE2E {
	t.Helper()
	h := newHarness(t)
	ctx := context.Background()

	migrator, err := rivermigrate.New(riverpgxv5.New(h.pool), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		t.Fatalf("migrating the job queue: %v", err)
	}

	provider := &fakeOpenAI{}
	if handler == nil {
		handler = provider
	}
	var toolProvider chat.ToolProvider
	if tools != nil {
		toolProvider = tools(h)
	}
	providerSrv := httptest.NewServer(handler)
	t.Cleanup(providerSrv.Close)

	chats := store.NewChatStore(h.pool)
	bots := store.NewBotStore(h.pool)
	hub := stream.NewHub(store.NewRunEventStore(h.pool), stream.Options{FlushInterval: 20 * time.Millisecond})
	runner := chat.NewRunner(chat.Deps{
		Store: chats, Hub: hub, LLM: llm.New(&http.Client{}), Bots: bots,
		Memory: e2eMemory{}, Configs: e2eConfigs{base: providerSrv.URL}, Images: stubImages{},
		Timezones: service.NewAppSettingsService(store.NewAppSettingsStore(h.pool)),
		Tools:     toolProvider,
	})
	workers := river.NewWorkers()
	river.AddWorker(workers, chat.NewWorker(runner))
	client, err := river.NewClient(riverpgxv5.New(h.pool), &river.Config{
		Queues:  map[string]river.QueueConfig{chat.QueueName: {MaxWorkers: 4}},
		Workers: workers,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := chat.NewService(chats, bots, chat.RiverJobs{Client: client}, hub)

	srv := httptest.NewServer(httpapi.New(httpapi.Deps{JWTSecret: testSecret, Chat: svc, Hub: hub}))
	t.Cleanup(srv.Close)

	runCtx, cancelRun := context.WithCancel(context.Background())
	hub.Start(runCtx)
	if err := client.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		runner.BeginShutdown()
		_ = client.StopAndCancel(stopCtx)
		_ = hub.Shutdown(stopCtx)
		cancelRun()
	})
	return &chatE2E{h: h, base: srv.URL, provider: provider}
}

func (e *chatE2E) request(t *testing.T, ctx context.Context, method, path, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.h.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (e *chatE2E) getJSON(t *testing.T, path string, out any) {
	t.Helper()
	res := e.request(t, context.Background(), http.MethodGet, path, "")
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("GET %s = %d: %s", path, res.StatusCode, b)
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}

// sseReader reads UI Message Stream chunks until [DONE].
type sseReader struct {
	scan *bufio.Scanner
	done bool
}

func newSSE(res *http.Response) *sseReader {
	s := bufio.NewScanner(res.Body)
	s.Buffer(make([]byte, 0, 64<<10), 1<<20)
	return &sseReader{scan: s}
}

func (r *sseReader) next(t *testing.T) (map[string]any, bool) {
	t.Helper()
	for !r.done && r.scan.Scan() {
		line := r.scan.Text()
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			data, ok = strings.CutPrefix(line, "data:")
		}
		if !ok {
			continue
		}
		if data == "[DONE]" {
			r.done = true
			return nil, false
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("bad chunk %q: %v", data, err)
		}
		return chunk, true
	}
	return nil, false
}

func (r *sseReader) rest(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for {
		c, ok := r.next(t)
		if !ok {
			return out
		}
		out = append(out, c)
	}
}

func chunkTypes(chunks []map[string]any) []string {
	out := make([]string, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, c["type"].(string))
	}
	return out
}

func deltaText(chunks []map[string]any) string {
	var b strings.Builder
	for _, c := range chunks {
		if c["type"] == "text-delta" {
			b.WriteString(c["delta"].(string))
		}
	}
	return b.String()
}

type e2eMessage struct {
	ID       string           `json:"id"`
	Role     string           `json:"role"`
	Parts    []map[string]any `json:"parts"`
	Metadata map[string]any   `json:"metadata"`
}

func (m e2eMessage) text() string {
	var b strings.Builder
	for _, p := range m.Parts {
		if p["type"] == "text" {
			b.WriteString(p["text"].(string))
		}
	}
	return b.String()
}

func chatBody(messageID, text string) string {
	b, _ := json.Marshal(map[string]any{
		"trigger": "submit-message",
		"message": map[string]any{"id": messageID, "role": "user",
			"parts": []map[string]any{{"type": "text", "text": text}}},
	})
	return string(b)
}

func (e *chatE2E) openConversation(t *testing.T) string {
	t.Helper()
	memo := e.h.seedMemoRow(t, "today I went for a walk")
	botID := seedAutoReplyBot(t, e.h)
	res := e.request(t, context.Background(), http.MethodPost,
		"/api/memos/"+memo.id.String()+"/conversations", `{"botId":"`+botID.String()+`"}`)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("open conversation = %d: %s", res.StatusCode, b)
	}
	var conv struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&conv); err != nil {
		t.Fatal(err)
	}
	return conv.ID
}

// ---- tests ----

func TestChatStreamsPersistsAndDeduplicatesOverHTTP(t *testing.T) {
	e := newChatE2E(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if res, err := http.Get(e.base + "/api/stream"); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated stream = %v, %v", res, err)
	}

	// Follow the user's notification stream while the run happens.
	notifyCtx, stopNotify := context.WithCancel(ctx)
	notifyRes := e.request(t, notifyCtx, http.MethodGet, "/api/stream", "")
	var notifications strings.Builder
	var notifyWG sync.WaitGroup
	notifyWG.Add(1)
	go func() {
		defer notifyWG.Done()
		b, _ := io.ReadAll(notifyRes.Body)
		notifications.Write(b)
	}()

	convID := e.openConversation(t)
	res := e.request(t, ctx, http.MethodPost, "/api/conversations/"+convID+"/chat", chatBody("msg-client-1", "你好"))
	if res.StatusCode != http.StatusOK || res.Header.Get("x-vercel-ai-ui-message-stream") != "v1" {
		t.Fatalf("chat = %d header=%q", res.StatusCode, res.Header.Get("x-vercel-ai-ui-message-stream"))
	}
	chunks := newSSE(res).rest(t)
	res.Body.Close()
	types := strings.Join(chunkTypes(chunks), ",")
	for _, want := range []string{"start", "reasoning-delta", "text-delta", "finish"} {
		if !strings.Contains(types, want) {
			t.Fatalf("stream missing %s: %s", want, types)
		}
	}
	if chunks[0]["type"] != "start" || chunks[len(chunks)-1]["type"] != "finish" {
		t.Fatalf("stream order: %s", types)
	}
	if got := deltaText(chunks); got != "你好呀😀" {
		t.Fatalf("streamed text = %q", got)
	}
	assistantID := chunks[0]["messageId"].(string)

	var history []e2eMessage
	e.getJSON(t, "/api/conversations/"+convID+"/messages", &history)
	if len(history) != 2 || history[0].Role != "user" || history[0].text() != "你好" ||
		history[1].ID != assistantID || history[1].text() != "你好呀😀" ||
		history[1].Metadata["status"] != "completed" {
		t.Fatalf("history = %+v", history)
	}
	if history[1].Parts[0]["type"] == "reasoning" && history[1].Parts[0]["text"] != "想一下" {
		t.Fatalf("reasoning part = %v", history[1].Parts[0])
	}

	// Re-sending the same client message replays the stored answer.
	calls := e.provider.requests.Load()
	res = e.request(t, ctx, http.MethodPost, "/api/conversations/"+convID+"/chat", chatBody("msg-client-1", "你好"))
	dup := newSSE(res).rest(t)
	res.Body.Close()
	if deltaText(dup) != "你好呀😀" || dup[0]["messageId"] != assistantID || e.provider.requests.Load() != calls {
		t.Fatalf("resend: text=%q id=%v provider calls %d→%d", deltaText(dup), dup[0]["messageId"], calls, e.provider.requests.Load())
	}
	e.getJSON(t, "/api/conversations/"+convID+"/messages", &history)
	if len(history) != 2 {
		t.Fatalf("resend added messages: %d", len(history))
	}

	// No live run: resume answers 204, as AI SDK expects.
	res = e.request(t, ctx, http.MethodGet, "/api/conversations/"+convID+"/stream", "")
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("resume without a run = %d", res.StatusCode)
	}

	time.Sleep(200 * time.Millisecond)
	stopNotify()
	notifyWG.Wait()
	if got := notifications.String(); !strings.Contains(got, `"status":"succeeded"`) || !strings.Contains(got, convID) {
		t.Fatalf("notifications = %q", got)
	}
}

func TestChatCancelAndResumeOverHTTP(t *testing.T) {
	e := newChatE2E(t)
	e.provider.slow.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	convID := e.openConversation(t)

	// Start a reply, read until text arrives, then drop the connection.
	sendCtx, dropSend := context.WithCancel(ctx)
	res := e.request(t, sendCtx, http.MethodPost, "/api/conversations/"+convID+"/chat", chatBody("msg-slow", "讲个长故事"))
	first := newSSE(res)
	var runID string
	for {
		c, ok := first.next(t)
		if !ok {
			t.Fatal("stream ended before any text")
		}
		if c["type"] == "start" {
			if meta, ok := c["messageMetadata"].(map[string]any); ok {
				runID, _ = meta["runId"].(string)
			}
		}
		if c["type"] == "text-delta" {
			break
		}
	}
	dropSend()
	res.Body.Close()
	if runID == "" {
		t.Fatal("start chunk carried no runId")
	}

	// The run keeps going; resume replays it from the start.
	res = e.request(t, ctx, http.MethodGet, "/api/conversations/"+convID+"/stream", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("resume = %d", res.StatusCode)
	}
	resumed := newSSE(res)
	var replayed []map[string]any
	for {
		c, ok := resumed.next(t)
		if !ok {
			t.Fatal("resumed stream ended before the replayed text")
		}
		replayed = append(replayed, c)
		if c["type"] == "text-delta" {
			break
		}
	}
	if replayed[0]["type"] != "start" || deltaText(replayed) != "你好" {
		t.Fatalf("replay = %v", chunkTypes(replayed))
	}

	// Stopping ends the resumed stream with abort and keeps the partial text.
	stopRes := e.request(t, ctx, http.MethodPost, "/api/runs/"+runID+"/cancel", "")
	stopRes.Body.Close()
	if stopRes.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel = %d", stopRes.StatusCode)
	}
	tail := resumed.rest(t)
	res.Body.Close()
	if len(tail) == 0 || tail[len(tail)-1]["type"] != "abort" || !resumed.done {
		t.Fatalf("after cancel: %v done=%v", chunkTypes(tail), resumed.done)
	}

	var history []e2eMessage
	e.getJSON(t, "/api/conversations/"+convID+"/messages", &history)
	if len(history) != 2 || history[1].text() != "你好" || history[1].Metadata["status"] != "interrupted" {
		t.Fatalf("history after cancel = %+v", history)
	}

	// Cancelling again is a no-op, and a new turn is accepted.
	again := e.request(t, ctx, http.MethodPost, "/api/runs/"+runID+"/cancel", "")
	again.Body.Close()
	if again.StatusCode != http.StatusNoContent {
		t.Fatalf("second cancel = %d", again.StatusCode)
	}
	e.provider.slow.Store(false)
	res = e.request(t, ctx, http.MethodPost, "/api/conversations/"+convID+"/chat", chatBody("msg-next", "继续"))
	next := newSSE(res).rest(t)
	res.Body.Close()
	if deltaText(next) != "你好呀😀" {
		t.Fatalf("next turn = %v", chunkTypes(next))
	}

}
