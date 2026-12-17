package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

func TestValidateServerURL(t *testing.T) {
	cases := []struct {
		raw     string
		private bool
		ok      bool
	}{
		{"https://mcp.example.com/mcp", false, true},
		{"http://mcp.example.com/mcp", false, false},
		{"http://127.0.0.1:9000/mcp", true, true},
		{"https://127.0.0.1/mcp", false, false},
		{"https://10.1.2.3/mcp", false, false},
		{"https://169.254.169.254/latest", false, false},
		{"https://[::1]/mcp", false, false},
		{"https://localhost/mcp", false, false},
		{"https://user:pw@mcp.example.com", false, false},
		{"ftp://mcp.example.com", false, false},
		{"not a url", false, false},
	}
	for _, c := range cases {
		_, err := ValidateServerURL(c.raw, c.private)
		if (err == nil) != c.ok {
			t.Errorf("ValidateServerURL(%q, %v) err=%v, want ok=%v", c.raw, c.private, err, c.ok)
		}
	}
}

func TestBlockedAddr(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "172.16.0.1", "169.254.169.254", "100.64.0.1", "::1", "fe80::1", "0.0.0.0", "::ffff:127.0.0.1"} {
		if !blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2606:4700::1111"} {
		if blockedAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestGuardedClientRefusesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	if _, err := NewHTTPClient(false).Get(srv.URL); err == nil {
		t.Fatal("the guarded client reached a loopback address")
	}
	resp, err := NewHTTPClient(true).Get(srv.URL)
	if err != nil {
		t.Fatalf("the development client should reach loopback: %v", err)
	}
	_ = resp.Body.Close()
}

func TestSealerRoundTrip(t *testing.T) {
	s, err := NewSealer("secret")
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := s.Seal([]byte(`{"Authorization":"Bearer x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "Bearer") {
		t.Fatal("sealed data contains the plain text")
	}
	plain, err := s.Open(sealed)
	if err != nil || string(plain) != `{"Authorization":"Bearer x"}` {
		t.Fatalf("Open = %q, %v", plain, err)
	}
	other, _ := NewSealer("another")
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("a different secret opened the data")
	}
}

func TestParseSkill(t *testing.T) {
	doc, err := ParseSkill("---\nname: weekly-review\ndescription: Summarise the week's memos.\n---\n\n# Steps\n1. Search memos.\n")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Name != "weekly-review" || doc.Description != "Summarise the week's memos." || !strings.HasPrefix(doc.Body, "# Steps") {
		t.Fatalf("unexpected document %+v", doc)
	}
	for _, bad := range []string{
		"no frontmatter",
		"---\nname: Weekly Review\ndescription: x\n---\nbody",
		"---\nname: a--b\ndescription: x\n---\nbody",
		"---\nname: ok\n---\nbody",
		"---\nname: ok\ndescription: x\n---\n",
	} {
		if _, err := ParseSkill(bad); err == nil {
			t.Errorf("ParseSkill(%q) should fail", bad)
		}
	}
}

func TestValidateSkillFiles(t *testing.T) {
	if _, err := ValidateSkillFiles([]SkillFileInput{{Path: "references/a.md", Content: "a"}, {Path: "scripts/run.py", Content: "print()"}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/etc/passwd", "../x", "a/../../x", "a//b", "a\\b", "SKILL.md", ""} {
		if _, err := ValidateSkillFiles([]SkillFileInput{{Path: p, Content: "x"}}); err == nil {
			t.Errorf("path %q should be refused", p)
		}
	}
	if _, err := ValidateSkillFiles([]SkillFileInput{{Path: "a.md"}, {Path: "a.md"}}); err == nil {
		t.Error("duplicate paths should be refused")
	}
}

func TestExposedName(t *testing.T) {
	if got := exposedName("My Server!", "get.weather"); got != "My_Server__get_weather" {
		t.Fatalf("exposedName = %q", got)
	}
	if got := exposedName(strings.Repeat("s", 50), strings.Repeat("t", 50)); len(got) != 64 {
		t.Fatalf("long names are cut to 64, got %d", len(got))
	}
}

// ---- toolbox against a real streamable HTTP MCP server ----

type stubStore struct {
	Store
	skill domain.Skill
	file  domain.SkillFile
}

func (s stubStore) Skill(_ context.Context, _, id uuid.UUID) (domain.Skill, error) {
	if id != s.skill.ID {
		return domain.Skill{}, domain.ErrNoRows
	}
	return s.skill, nil
}

func (s stubStore) SkillFile(_ context.Context, id uuid.UUID, path string) (domain.SkillFile, error) {
	if id != s.skill.ID || path != s.file.Path {
		return domain.SkillFile{}, domain.ErrNoRows
	}
	return s.file, nil
}

type echoInput struct {
	Text string `json:"text"`
}

func newMCPServer(t *testing.T, sawAuth *atomic.Value) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echo text back"},
		func(_ context.Context, _ *mcp.CallToolRequest, in echoInput) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "echo: " + in.Text}}}, nil, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "fail", Description: "Always fails"},
		func(_ context.Context, _ *mcp.CallToolRequest, _ echoInput) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "quota exceeded"}}}, nil, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Get("Authorization"); v != "" {
			sawAuth.Store(v)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestToolboxCallsMCPAndSkills(t *testing.T) {
	ctx := context.Background()
	var sawAuth atomic.Value
	srv := newMCPServer(t, &sawAuth)

	sealer, _ := NewSealer("secret")
	skill := domain.Skill{ID: uuid.New(), Name: "weekly-review", Description: "Review the week", Body: "Do the review.",
		Files: []domain.SkillFile{{Path: "references/guide.md", Size: 5}}}
	svc := NewService(stubStore{skill: skill, file: domain.SkillFile{Path: "references/guide.md", Content: "guide"}},
		nil, sealer, Options{AllowPrivateURLs: true})

	server := domain.MCPServer{ID: uuid.New(), Name: "Test Server", URL: srv.URL}
	if err := svc.setHeaders(&server, map[string]string{"authorization": "Bearer token-1"}); err != nil {
		t.Fatal(err)
	}
	if len(server.HeaderNames) != 1 || server.HeaderNames[0] != "Authorization" {
		t.Fatalf("header names = %v", server.HeaderNames)
	}

	listed, err := svc.listTools(ctx, server)
	if err != nil {
		t.Fatalf("listing tools: %v", err)
	}
	if len(listed) != 2 || sawAuth.Load() != "Bearer token-1" {
		t.Fatalf("listed %d tools, auth header %v", len(listed), sawAuth.Load())
	}
	server.Tools = listed

	tb := svc.newToolbox(uuid.New(), domain.BotToolset{Servers: []domain.MCPServer{server}, Skills: []domain.Skill{skill}})
	defer func() { _ = tb.Close() }()
	names := map[string]bool{}
	for _, d := range tb.Definitions() {
		names[d.Name] = true
	}
	for _, want := range []string{"Test_Server__echo", "Test_Server__fail", "load_skill", "read_skill_file"} {
		if !names[want] {
			t.Fatalf("missing tool %s in %v", want, names)
		}
	}
	if !strings.Contains(tb.Prompt(), "weekly-review: Review the week") || strings.Contains(tb.Prompt(), "Do the review.") {
		t.Fatalf("the prompt lists skills by name and description only: %q", tb.Prompt())
	}

	out, err := tb.Call(ctx, "Test_Server__echo", map[string]any{"text": "hi"})
	if err != nil || out != "echo: hi" {
		t.Fatalf("echo = %v, %v", out, err)
	}
	if _, err := tb.Call(ctx, "Test_Server__fail", map[string]any{"text": "x"}); err == nil || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("a tool error should surface its text, got %v", err)
	}
	if _, err := tb.Call(ctx, "missing", nil); err == nil {
		t.Fatal("an unknown tool should fail")
	}

	loaded, err := tb.Call(ctx, "load_skill", map[string]any{"name": "weekly-review"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(loaded)
	if !strings.Contains(string(raw), "Do the review.") || !strings.Contains(string(raw), "references/guide.md") {
		t.Fatalf("load_skill = %s", raw)
	}
	if out, err := tb.Call(ctx, "read_skill_file", map[string]any{"name": "weekly-review", "path": "references/guide.md"}); err != nil || out != "guide" {
		t.Fatalf("read_skill_file = %v, %v", out, err)
	}
	if _, err := tb.Call(ctx, "load_skill", map[string]any{"name": "other"}); err == nil {
		t.Fatal("a skill the bot was not given should not load")
	}
}
