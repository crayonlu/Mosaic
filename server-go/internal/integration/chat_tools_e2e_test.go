package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crayonlu/mosaic/server-go/internal/chat"
	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/store"
	"github.com/crayonlu/mosaic/server-go/internal/tools"
)

// toolCallingProvider is an OpenAI-compatible model that calls one tool on the
// first step and answers with text once the tool result is in the request.
type toolCallingProvider struct {
	tool   string
	mu     sync.Mutex
	bodies []string
}

func (p *toolCallingProvider) requests() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.bodies...)
}

func (p *toolCallingProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := string(raw)
	p.mu.Lock()
	p.bodies = append(p.bodies, body)
	p.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	send := func(choice string) {
		fmt.Fprintf(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-model\",\"choices\":[%s]}\n\n", choice)
		w.(http.Flusher).Flush()
	}
	if strings.Contains(body, `"role":"tool"`) {
		send(`{"index":0,"delta":{"role":"assistant","content":"The tool answered."}}`)
		send(`{"index":0,"delta":{},"finish_reason":"stop"}`)
	} else {
		send(`{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"` + p.tool + `","arguments":""}}]}}`)
		send(`{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"text\":\"hi\"}"}}]}}`)
		send(`{"index":0,"delta":{},"finish_reason":"tool_calls"}`)
	}
	fmt.Fprint(w, "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-model\",\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":4,\"total_tokens\":7}}\n\n")
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// echoLog records what the MCP server was called with.
type echoLog struct {
	mu    sync.Mutex
	texts []string
	auth  string
}

func (l *echoLog) snapshot() ([]string, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.texts...), l.auth
}

type echoArgs struct {
	Text string `json:"text"`
}

func newEchoMCPServer(t *testing.T, log *echoLog) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "echo", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echo text back"},
		func(_ context.Context, _ *mcp.CallToolRequest, in echoArgs) (*mcp.CallToolResult, any, error) {
			log.mu.Lock()
			log.texts = append(log.texts, in.Text)
			log.mu.Unlock()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "echo: " + in.Text}}}, nil, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Get("Authorization"); v != "" {
			log.mu.Lock()
			log.auth = v
			log.mu.Unlock()
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestChatRunCallsAnMCPToolOverHTTP(t *testing.T) {
	log := &echoLog{}
	mcpSrv := newEchoMCPServer(t, log)
	provider := &toolCallingProvider{tool: "notes__echo"}

	var svc *tools.Service
	e := newChatE2EWith(t, provider, func(h *harness) chat.ToolProvider {
		sealer, err := tools.NewSealer("integration-mcp-secret")
		if err != nil {
			t.Fatal(err)
		}
		svc = tools.NewService(store.NewAgentToolStore(h.pool), store.NewBotStore(h.pool), sealer,
			tools.Options{AllowPrivateURLs: true})
		return func(ctx context.Context, conv chat.Conversation, bot domain.Bot) (chat.Toolbox, error) {
			tb, err := svc.ForBot(ctx, conv.UserID, bot.ID)
			if err != nil || tb == nil {
				return nil, err
			}
			return tb, nil
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := e.h

	// Registering the server lists its tools; the header value is sealed.
	headers := map[string]string{"Authorization": "Bearer mcp-token"}
	srv, err := svc.CreateServer(ctx, h.userID.String(),
		tools.MCPServerInput{Name: "notes", URL: mcpSrv.URL, Headers: &headers})
	if err != nil {
		t.Fatal(err)
	}
	if srv.LastError != nil || len(srv.Tools) != 1 || srv.Tools[0].Name != "echo" {
		t.Fatalf("registered server = %+v (lastError %v)", srv, srv.LastError)
	}

	memo := h.seedMemoRow(t, "today I went for a walk")
	botID := seedAutoReplyBot(t, h)
	if _, err := svc.SetCapabilities(ctx, h.userID.String(), botID,
		[]domain.BotCapability{{Kind: domain.CapabilityMCP, Ref: srv.ID.String()}}); err != nil {
		t.Fatal(err)
	}

	res := e.request(t, ctx, http.MethodPost,
		"/api/memos/"+memo.id.String()+"/conversations", `{"botId":"`+botID.String()+`"}`)
	var conv struct {
		ID string `json:"id"`
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("open conversation = %d: %s", res.StatusCode, b)
	}
	if err := json.NewDecoder(res.Body).Decode(&conv); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	res = e.request(t, ctx, http.MethodPost, "/api/conversations/"+conv.ID+"/chat", chatBody("msg-tool-1", "use the tool"))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("chat = %d", res.StatusCode)
	}
	chunks := newSSE(res).rest(t)
	res.Body.Close()

	types := strings.Join(chunkTypes(chunks), ",")
	for _, want := range []string{"tool-input-start", "tool-input-available", "tool-output-available", "text-delta", "finish"} {
		if !strings.Contains(types, want) {
			t.Fatalf("stream missing %s: %s", want, types)
		}
	}
	var output string
	for _, c := range chunks {
		if c["type"] == "tool-output-available" {
			output = fmt.Sprint(c["output"])
		}
	}
	if !strings.Contains(output, "echo: hi") {
		t.Fatalf("tool output = %q", output)
	}
	if got := deltaText(chunks); got != "The tool answered." {
		t.Fatalf("streamed text = %q", got)
	}

	// The model saw the tool and its system note, then the tool's result.
	bodies := provider.requests()
	if len(bodies) != 2 {
		t.Fatalf("model requests = %d", len(bodies))
	}
	if !strings.Contains(bodies[0], `"name":"notes__echo"`) || !strings.Contains(bodies[0], "---TOOLS---") {
		t.Fatalf("first request lacks the tool: %s", bodies[0])
	}
	if !strings.Contains(bodies[1], "echo: hi") {
		t.Fatalf("second request lacks the tool result: %s", bodies[1])
	}
	texts, auth := log.snapshot()
	if len(texts) != 1 || texts[0] != "hi" || auth != "Bearer mcp-token" {
		t.Fatalf("MCP calls = %v, auth = %q", texts, auth)
	}

	// The stored assistant message keeps the tool step.
	var history []e2eMessage
	e.getJSON(t, "/api/conversations/"+conv.ID+"/messages", &history)
	if len(history) != 2 || history[1].text() != "The tool answered." {
		t.Fatalf("history = %+v", history)
	}
	found := false
	for _, p := range history[1].Parts {
		if p["type"] == "dynamic-tool" && p["state"] == "output-available" && p["toolName"] == "notes__echo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("assistant parts = %+v", history[1].Parts)
	}
}
