package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/tools"
)

// fakeAgentToolStore is an in-memory tools.Store.
type fakeAgentToolStore struct {
	mu      sync.Mutex
	bots    *fakeBotStore
	servers map[uuid.UUID]domain.MCPServer
	skills  map[uuid.UUID]domain.Skill
	files   map[uuid.UUID][]domain.SkillFile
	caps    map[uuid.UUID][]domain.BotCapability
}

func newFakeAgentToolStore(bots *fakeBotStore) *fakeAgentToolStore {
	return &fakeAgentToolStore{
		bots:    bots,
		servers: map[uuid.UUID]domain.MCPServer{},
		skills:  map[uuid.UUID]domain.Skill{},
		files:   map[uuid.UUID][]domain.SkillFile{},
		caps:    map[uuid.UUID][]domain.BotCapability{},
	}
}

func (f *fakeAgentToolStore) ListMCPServers(_ context.Context, userID uuid.UUID) ([]domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []domain.MCPServer{}
	for _, s := range f.servers {
		if s.UserID == userID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fakeAgentToolStore) MCPServer(_ context.Context, userID, id uuid.UUID) (domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.servers[id]
	if !ok || s.UserID != userID {
		return domain.MCPServer{}, domain.ErrNoRows
	}
	return s, nil
}

func (f *fakeAgentToolStore) nameTaken(userID, id uuid.UUID, name string) bool {
	for _, s := range f.servers {
		if s.UserID == userID && s.ID != id && s.Name == name {
			return true
		}
	}
	return false
}

func (f *fakeAgentToolStore) CreateMCPServer(_ context.Context, srv domain.MCPServer) (domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if srv.ID == uuid.Nil {
		srv.ID = uuid.New()
	}
	if f.nameTaken(srv.UserID, srv.ID, srv.Name) {
		return domain.MCPServer{}, domain.Conflict("An MCP server with this name already exists")
	}
	f.servers[srv.ID] = srv
	return srv, nil
}

func (f *fakeAgentToolStore) UpdateMCPServer(_ context.Context, srv domain.MCPServer) (domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.servers[srv.ID]
	if !ok || old.UserID != srv.UserID {
		return domain.MCPServer{}, domain.ErrNoRows
	}
	if f.nameTaken(srv.UserID, srv.ID, srv.Name) {
		return domain.MCPServer{}, domain.Conflict("An MCP server with this name already exists")
	}
	f.servers[srv.ID] = srv
	return srv, nil
}

func (f *fakeAgentToolStore) DeleteMCPServer(_ context.Context, userID, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.servers[id]
	if !ok || s.UserID != userID {
		return false, nil
	}
	delete(f.servers, id)
	return true, nil
}

func (f *fakeAgentToolStore) SetMCPTools(_ context.Context, id uuid.UUID, list []domain.MCPTool, lastError *string, checkedAt int64) (domain.MCPServer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.servers[id]
	if !ok {
		return domain.MCPServer{}, domain.ErrNoRows
	}
	if lastError == nil {
		s.Tools = list
	}
	s.LastError = lastError
	s.CheckedAt = &checkedAt
	f.servers[id] = s
	return s, nil
}

// listed strips file contents, as the real store's listings do.
func (f *fakeAgentToolStore) listed(s domain.Skill) domain.Skill {
	files := make([]domain.SkillFile, 0, len(f.files[s.ID]))
	for _, file := range f.files[s.ID] {
		files = append(files, domain.SkillFile{Path: file.Path, Size: file.Size})
	}
	s.Files = files
	return s
}

func (f *fakeAgentToolStore) ListSkills(_ context.Context, userID uuid.UUID) ([]domain.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []domain.Skill{}
	for _, s := range f.skills {
		if s.UserID == userID {
			out = append(out, f.listed(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fakeAgentToolStore) Skill(_ context.Context, userID, id uuid.UUID) (domain.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.skills[id]
	if !ok || s.UserID != userID {
		return domain.Skill{}, domain.ErrNoRows
	}
	return f.listed(s), nil
}

func (f *fakeAgentToolStore) SkillFile(_ context.Context, skillID uuid.UUID, path string) (domain.SkillFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, file := range f.files[skillID] {
		if file.Path == path {
			return file, nil
		}
	}
	return domain.SkillFile{}, domain.ErrNoRows
}

// UpsertSkill replaces a same-named skill of the user and bumps its version.
func (f *fakeAgentToolStore) UpsertSkill(_ context.Context, skill domain.Skill) (domain.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.skills {
		if existing.UserID == skill.UserID && existing.Name == skill.Name {
			skill.ID = existing.ID
			skill.Version = existing.Version + 1
			skill.CreatedAt = existing.CreatedAt
			skill.Enabled = existing.Enabled
		}
	}
	if skill.ID == uuid.Nil {
		skill.ID = uuid.New()
		skill.Version = 1
		skill.Enabled = true
	}
	f.files[skill.ID] = append([]domain.SkillFile(nil), skill.Files...)
	skill.Files = nil
	f.skills[skill.ID] = skill
	return f.listed(skill), nil
}

func (f *fakeAgentToolStore) SetSkillEnabled(_ context.Context, userID, id uuid.UUID, enabled bool, now int64) (domain.Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.skills[id]
	if !ok || s.UserID != userID {
		return domain.Skill{}, domain.ErrNoRows
	}
	s.Enabled = enabled
	s.UpdatedAt = now
	f.skills[id] = s
	return f.listed(s), nil
}

func (f *fakeAgentToolStore) DeleteSkill(_ context.Context, userID, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.skills[id]
	if !ok || s.UserID != userID {
		return false, nil
	}
	delete(f.skills, id)
	delete(f.files, id)
	return true, nil
}

func (f *fakeAgentToolStore) BotCapabilities(_ context.Context, botID uuid.UUID) ([]domain.BotCapability, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.BotCapability{}, f.caps[botID]...), nil
}

func (f *fakeAgentToolStore) ReplaceBotCapabilities(_ context.Context, botID uuid.UUID, caps []domain.BotCapability, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.caps[botID] = append([]domain.BotCapability(nil), caps...)
	return nil
}

func (f *fakeAgentToolStore) BotToolset(ctx context.Context, userID, botID uuid.UUID) (domain.BotToolset, error) {
	if _, err := f.bots.ByID(ctx, userID, botID); err != nil {
		return domain.BotToolset{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var set domain.BotToolset
	for _, c := range f.caps[botID] {
		id, _ := uuid.Parse(c.Ref)
		switch c.Kind {
		case domain.CapabilityBuiltin:
			set.Builtins = append(set.Builtins, c.Ref)
		case domain.CapabilityMCP:
			if s, ok := f.servers[id]; ok && s.Enabled {
				set.Servers = append(set.Servers, s)
			}
		case domain.CapabilitySkill:
			if s, ok := f.skills[id]; ok && s.Enabled {
				set.Skills = append(set.Skills, s)
			}
		}
	}
	return set, nil
}

// ---- route tests ----

const demoSkillBody = `{"markdown":"---\nname: demo\ndescription: Demo skill\n---\nUse the demo.",` +
	`"files":[{"path":"reference/notes.md","content":"notes"}]}`

func decodeAgentJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return out
}

func TestAgentToolRoutesManageSkillsServersAndCapabilities(t *testing.T) {
	cs := newContractServer(t)
	ctx := context.Background()
	call := func(method, path, body string) (int, []byte) {
		rec := doJSON(t, cs.handler, method, path, body, cs.userToken)
		return rec.Code, rec.Body.Bytes()
	}

	bot, err := cs.bots.Create(ctx, domain.Bot{ID: uuid.New(), UserID: cs.userID, Name: "scribe"})
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := cs.bots.Create(ctx, domain.Bot{ID: uuid.New(), UserID: uuid.New(), Name: "other"})
	if err != nil {
		t.Fatal(err)
	}

	// Skills: upload, re-upload replaces, list omits the body.
	code, raw := call(http.MethodPost, "/api/skills", demoSkillBody)
	if code != http.StatusCreated {
		t.Fatalf("upload skill = %d %s", code, raw)
	}
	skill := decodeAgentJSON[skillResponse](t, raw)
	if skill.Name != "demo" || skill.Body == nil || !strings.Contains(*skill.Body, "Use the demo.") ||
		len(skill.Files) != 1 || skill.Files[0].Path != "reference/notes.md" || !skill.Enabled {
		t.Fatalf("uploaded skill = %+v", skill)
	}
	code, raw = call(http.MethodPost, "/api/skills", strings.Replace(demoSkillBody, "Demo skill", "Demo skill v2", 1))
	if code != http.StatusCreated {
		t.Fatalf("re-upload skill = %d %s", code, raw)
	}
	if again := decodeAgentJSON[skillResponse](t, raw); again.ID != skill.ID || again.Version != 2 || again.Description != "Demo skill v2" {
		t.Fatalf("re-uploaded skill = %+v", again)
	}
	code, raw = call(http.MethodGet, "/api/skills", "")
	if list := decodeAgentJSON[[]skillResponse](t, raw); code != http.StatusOK || len(list) != 1 || list[0].Body != nil {
		t.Fatalf("list skills = %d %s", code, raw)
	}
	if code, raw = call(http.MethodPost, "/api/skills", `{"markdown":"no frontmatter"}`); code != http.StatusBadRequest {
		t.Fatalf("invalid skill = %d %s", code, raw)
	}
	if code, raw = call(http.MethodPatch, "/api/skills/"+skill.ID, `{}`); code != http.StatusBadRequest {
		t.Fatalf("patch without enabled = %d %s", code, raw)
	}

	// MCP servers: header values are write-only; private addresses are refused.
	code, raw = call(http.MethodPost, "/api/mcp-servers",
		`{"name":"docs","url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer s3cret-value"},"enabled":false}`)
	if code != http.StatusCreated {
		t.Fatalf("create server = %d %s", code, raw)
	}
	if strings.Contains(string(raw), "s3cret-value") {
		t.Fatalf("server response leaks a header value: %s", raw)
	}
	server := decodeAgentJSON[mcpServerResponse](t, raw)
	if len(server.HeaderNames) != 1 || server.Enabled {
		t.Fatalf("created server = %+v", server)
	}
	if code, raw = call(http.MethodPost, "/api/mcp-servers", `{"name":"local","url":"https://127.0.0.1/mcp"}`); code != http.StatusBadRequest {
		t.Fatalf("private server = %d %s", code, raw)
	}
	if code, raw = call(http.MethodPost, "/api/mcp-servers", `{"name":"plain","url":"http://mcp.example.com/mcp"}`); code != http.StatusBadRequest {
		t.Fatalf("http server = %d %s", code, raw)
	}
	code, raw = call(http.MethodGet, "/api/mcp-servers", "")
	if list := decodeAgentJSON[[]mcpServerResponse](t, raw); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list servers = %d %s", code, raw)
	}

	// Capabilities: every reference must exist and belong to the caller.
	builtin := tools.BuiltinTools()[0].Name
	body := `{"capabilities":[{"kind":"builtin","ref":"` + builtin + `"},{"kind":"skill","ref":"` + skill.ID +
		`"},{"kind":"mcp","ref":"` + server.ID + `"},{"kind":"builtin","ref":"` + builtin + `"}]}`
	code, raw = call(http.MethodPut, "/api/bots/"+bot.ID.String()+"/capabilities", body)
	if code != http.StatusOK {
		t.Fatalf("set capabilities = %d %s", code, raw)
	}
	if caps := decodeAgentJSON[capabilitiesResponse](t, raw); len(caps.Selected) != 3 || len(caps.Builtins) == 0 ||
		len(caps.Servers) != 1 || len(caps.Skills) != 1 {
		t.Fatalf("capabilities = %s", raw)
	}
	code, raw = call(http.MethodGet, "/api/bots/"+bot.ID.String()+"/capabilities", "")
	if caps := decodeAgentJSON[capabilitiesResponse](t, raw); code != http.StatusOK || len(caps.Selected) != 3 {
		t.Fatalf("get capabilities = %d %s", code, raw)
	}
	for _, bad := range []string{
		`{"capabilities":[{"kind":"builtin","ref":"rm_rf"}]}`,
		`{"capabilities":[{"kind":"skill","ref":"` + uuid.NewString() + `"}]}`,
		`{"capabilities":[{"kind":"shell","ref":"x"}]}`,
	} {
		if code, raw = call(http.MethodPut, "/api/bots/"+bot.ID.String()+"/capabilities", bad); code != http.StatusBadRequest {
			t.Errorf("capabilities %s = %d %s", bad, code, raw)
		}
	}
	if code, raw = call(http.MethodGet, "/api/bots/"+stranger.ID.String()+"/capabilities", ""); code != http.StatusNotFound {
		t.Fatalf("another user's bot = %d %s", code, raw)
	}

	// Deleting removes the resource.
	if code, raw = call(http.MethodDelete, "/api/skills/"+skill.ID, ""); code != http.StatusNoContent {
		t.Fatalf("delete skill = %d %s", code, raw)
	}
	if code, _ = call(http.MethodGet, "/api/skills/"+skill.ID, ""); code != http.StatusNotFound {
		t.Fatalf("deleted skill = %d", code)
	}
	if code, raw = call(http.MethodDelete, "/api/mcp-servers/"+server.ID, ""); code != http.StatusNoContent {
		t.Fatalf("delete server = %d %s", code, raw)
	}
	if code, _ = call(http.MethodDelete, "/api/mcp-servers/"+server.ID, ""); code != http.StatusNotFound {
		t.Fatalf("deleting twice = %d", code)
	}
}
