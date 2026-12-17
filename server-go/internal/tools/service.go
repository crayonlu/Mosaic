package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

const (
	maxServers         = 20
	maxSkills          = 100
	maxCapabilities    = 64
	maxMCPTools        = 128
	maxHeaders         = 16
	maxToolOutputChars = 16000
	toolCallTimeout    = 60 * time.Second
	refreshTimeout     = 20 * time.Second
)

// Store persists MCP servers, skills and bot capabilities (store.AgentToolStore).
type Store interface {
	ListMCPServers(ctx context.Context, userID uuid.UUID) ([]domain.MCPServer, error)
	MCPServer(ctx context.Context, userID, id uuid.UUID) (domain.MCPServer, error)
	CreateMCPServer(ctx context.Context, srv domain.MCPServer) (domain.MCPServer, error)
	UpdateMCPServer(ctx context.Context, srv domain.MCPServer) (domain.MCPServer, error)
	DeleteMCPServer(ctx context.Context, userID, id uuid.UUID) (bool, error)
	SetMCPTools(ctx context.Context, id uuid.UUID, tools []domain.MCPTool, lastError *string, checkedAt int64) (domain.MCPServer, error)

	ListSkills(ctx context.Context, userID uuid.UUID) ([]domain.Skill, error)
	Skill(ctx context.Context, userID, id uuid.UUID) (domain.Skill, error)
	SkillFile(ctx context.Context, skillID uuid.UUID, path string) (domain.SkillFile, error)
	UpsertSkill(ctx context.Context, skill domain.Skill) (domain.Skill, error)
	SetSkillEnabled(ctx context.Context, userID, id uuid.UUID, enabled bool, now int64) (domain.Skill, error)
	DeleteSkill(ctx context.Context, userID, id uuid.UUID) (bool, error)

	BotCapabilities(ctx context.Context, botID uuid.UUID) ([]domain.BotCapability, error)
	ReplaceBotCapabilities(ctx context.Context, botID uuid.UUID, caps []domain.BotCapability, now int64) error
	BotToolset(ctx context.Context, userID, botID uuid.UUID) (domain.BotToolset, error)
}

// BotLookup confirms a bot belongs to the caller.
type BotLookup interface {
	ByID(ctx context.Context, userID, botID uuid.UUID) (domain.Bot, error)
}

// Options tune the service. AllowPrivateURLs permits http and private
// addresses for MCP servers, for local development only.
type Options struct {
	AllowPrivateURLs bool
	HTTPClient       *http.Client
	Now              func() int64
}

// Service manages MCP servers, skills and bot capabilities, and builds the
// toolbox of a chat run.
type Service struct {
	store        Store
	bots         BotLookup
	sealer       *Sealer
	allowPrivate bool
	http         *http.Client
	now          func() int64
	builtins     atomic.Pointer[Builtins]
}

func NewService(store Store, bots BotLookup, sealer *Sealer, opts Options) *Service {
	s := &Service{store: store, bots: bots, sealer: sealer, allowPrivate: opts.AllowPrivateURLs, http: opts.HTTPClient, now: opts.Now}
	if s.http == nil {
		s.http = NewHTTPClient(opts.AllowPrivateURLs)
	}
	if s.now == nil {
		s.now = func() int64 { return time.Now().UnixMilli() }
	}
	return s
}

// UseBuiltins sets the services the built-in tools read from. It is called
// once during startup, before any run.
func (s *Service) UseBuiltins(b Builtins) { s.builtins.Store(&b) }

func parseUser(userID string) (uuid.UUID, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return uuid.Nil, domain.InvalidUUID(err)
	}
	return id, nil
}

func orNotFound(err error, what string) error {
	if errors.Is(err, domain.ErrNoRows) {
		return domain.NotFound(what)
	}
	return err
}

func validName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", domain.InvalidInput("A name is 1-64 characters")
	}
	return name, nil
}

// ---- MCP servers ----

// MCPServerInput creates or changes a server. On update, empty Name and URL
// keep the stored values and nil Headers keep the stored headers.
type MCPServerInput struct {
	Name    string
	URL     string
	Headers *map[string]string
	Enabled *bool
}

func (s *Service) ListServers(ctx context.Context, userID string) ([]domain.MCPServer, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return nil, err
	}
	return s.store.ListMCPServers(ctx, uid)
}

// CreateServer stores a server and checks it once; a failed check is kept as
// its last error rather than failing the request.
func (s *Service) CreateServer(ctx context.Context, userID string, in MCPServerInput) (domain.MCPServer, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.MCPServer{}, err
	}
	existing, err := s.store.ListMCPServers(ctx, uid)
	if err != nil {
		return domain.MCPServer{}, err
	}
	if len(existing) >= maxServers {
		return domain.MCPServer{}, domain.InvalidInputf("You can add at most %d MCP servers", maxServers)
	}
	name, err := validName(in.Name)
	if err != nil {
		return domain.MCPServer{}, err
	}
	u, err := ValidateServerURL(in.URL, s.allowPrivate)
	if err != nil {
		return domain.MCPServer{}, err
	}
	now := s.now()
	srv := domain.MCPServer{UserID: uid, Name: name, URL: u, Enabled: true, HeaderNames: []string{}, CreatedAt: now, UpdatedAt: now}
	if in.Enabled != nil {
		srv.Enabled = *in.Enabled
	}
	if in.Headers != nil {
		if err := s.setHeaders(&srv, *in.Headers); err != nil {
			return domain.MCPServer{}, err
		}
	}
	created, err := s.store.CreateMCPServer(ctx, srv)
	if err != nil {
		return domain.MCPServer{}, err
	}
	if !created.Enabled {
		return created, nil
	}
	return s.refresh(ctx, created), nil
}

func (s *Service) UpdateServer(ctx context.Context, userID string, id uuid.UUID, in MCPServerInput) (domain.MCPServer, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.MCPServer{}, err
	}
	srv, err := s.store.MCPServer(ctx, uid, id)
	if err != nil {
		return domain.MCPServer{}, orNotFound(err, "MCP server")
	}
	reachChanged := false
	if strings.TrimSpace(in.Name) != "" {
		if srv.Name, err = validName(in.Name); err != nil {
			return domain.MCPServer{}, err
		}
	}
	if strings.TrimSpace(in.URL) != "" {
		u, err := ValidateServerURL(in.URL, s.allowPrivate)
		if err != nil {
			return domain.MCPServer{}, err
		}
		reachChanged = u != srv.URL
		srv.URL = u
	}
	if in.Headers != nil {
		if err := s.setHeaders(&srv, *in.Headers); err != nil {
			return domain.MCPServer{}, err
		}
		reachChanged = true
	}
	wasEnabled := srv.Enabled
	if in.Enabled != nil {
		srv.Enabled = *in.Enabled
	}
	srv.UpdatedAt = s.now()
	updated, err := s.store.UpdateMCPServer(ctx, srv)
	if err != nil {
		return domain.MCPServer{}, orNotFound(err, "MCP server")
	}
	if updated.Enabled && (reachChanged || !wasEnabled) {
		updated = s.refresh(ctx, updated)
	}
	return updated, nil
}

func (s *Service) DeleteServer(ctx context.Context, userID string, id uuid.UUID) error {
	uid, err := parseUser(userID)
	if err != nil {
		return err
	}
	ok, err := s.store.DeleteMCPServer(ctx, uid, id)
	if err != nil {
		return err
	}
	if !ok {
		return domain.NotFound("MCP server")
	}
	return nil
}

// RefreshServer reconnects and stores the server's current tool list.
func (s *Service) RefreshServer(ctx context.Context, userID string, id uuid.UUID) (domain.MCPServer, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.MCPServer{}, err
	}
	srv, err := s.store.MCPServer(ctx, uid, id)
	if err != nil {
		return domain.MCPServer{}, orNotFound(err, "MCP server")
	}
	return s.refresh(ctx, srv), nil
}

// refresh lists the server's tools. On failure the cached list stays and the
// error is recorded.
func (s *Service) refresh(ctx context.Context, srv domain.MCPServer) domain.MCPServer {
	listCtx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	tools, err := s.listTools(listCtx, srv)
	now := s.now()
	var lastErr *string
	if err != nil {
		msg := truncate(err.Error(), 300)
		lastErr = &msg
		tools = nil
	}
	updated, storeErr := s.store.SetMCPTools(context.WithoutCancel(ctx), srv.ID, tools, lastErr, now)
	if storeErr != nil {
		srv.LastError, srv.CheckedAt = lastErr, &now
		if err == nil {
			srv.Tools = tools
		}
		return srv
	}
	return updated
}

var headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// Headers the transport sets itself.
var reservedHeaders = map[string]bool{
	"host": true, "content-length": true, "content-type": true, "accept": true,
	"connection": true, "transfer-encoding": true, "mcp-session-id": true,
	"mcp-protocol-version": true, "last-event-id": true,
}

func (s *Service) setHeaders(srv *domain.MCPServer, headers map[string]string) error {
	if len(headers) > maxHeaders {
		return domain.InvalidInputf("A server can have at most %d headers", maxHeaders)
	}
	clean := make(map[string]string, len(headers))
	names := make([]string, 0, len(headers))
	for k, v := range headers {
		k = strings.TrimSpace(k)
		if !headerNamePattern.MatchString(k) || reservedHeaders[strings.ToLower(k)] {
			return domain.InvalidInputf("The header %q is not allowed", k)
		}
		if strings.ContainsAny(v, "\r\n") || len(v) > 4096 {
			return domain.InvalidInputf("The value of %s is not allowed", k)
		}
		key := http.CanonicalHeaderKey(k)
		clean[key] = v
		names = append(names, key)
	}
	sort.Strings(names)
	srv.HeaderNames = names
	if len(clean) == 0 {
		srv.HeadersSealed = nil
		return nil
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	sealed, err := s.sealer.Seal(raw)
	if err != nil {
		return domain.Internal(err)
	}
	srv.HeadersSealed = sealed
	return nil
}

func (s *Service) headers(srv domain.MCPServer) (map[string]string, error) {
	if len(srv.HeadersSealed) == 0 {
		return nil, nil
	}
	raw, err := s.sealer.Open(srv.HeadersSealed)
	if err != nil {
		return nil, errors.New("the stored headers could not be decrypted; set them again")
	}
	var out map[string]string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) connect(ctx context.Context, srv domain.MCPServer) (*mcp.ClientSession, error) {
	headers, err := s.headers(srv)
	if err != nil {
		return nil, err
	}
	base := s.http.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "mosaic", Version: "1.0"}, nil)
	return client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             srv.URL,
		HTTPClient:           &http.Client{Transport: headerTransport{base: base, headers: headers}},
		DisableStandaloneSSE: true,
	}, nil)
}

func (s *Service) listTools(ctx context.Context, srv domain.MCPServer) ([]domain.MCPTool, error) {
	session, err := s.connect(ctx, srv)
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	out := []domain.MCPTool{}
	cursor := ""
	for page := 0; page < 10; page++ {
		res, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, t := range res.Tools {
			if t == nil || t.Name == "" {
				continue
			}
			out = append(out, toMCPTool(t))
			if len(out) >= maxMCPTools {
				return out, nil
			}
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return out, nil
}

func toMCPTool(t *mcp.Tool) domain.MCPTool {
	out := domain.MCPTool{Name: t.Name, Description: truncate(t.Description, 1024)}
	if t.InputSchema != nil {
		if raw, err := json.Marshal(t.InputSchema); err == nil {
			_ = json.Unmarshal(raw, &out.InputSchema)
		}
	}
	return out
}

// ---- skills ----

func (s *Service) ListSkills(ctx context.Context, userID string) ([]domain.Skill, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return nil, err
	}
	return s.store.ListSkills(ctx, uid)
}

func (s *Service) GetSkill(ctx context.Context, userID string, id uuid.UUID) (domain.Skill, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.Skill{}, err
	}
	skill, err := s.store.Skill(ctx, uid, id)
	return skill, orNotFound(err, "skill")
}

// UploadSkill stores a skill; uploading a name that exists replaces it and
// bumps its version.
func (s *Service) UploadSkill(ctx context.Context, userID, markdown string, files []SkillFileInput) (domain.Skill, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.Skill{}, err
	}
	doc, err := ParseSkill(markdown)
	if err != nil {
		return domain.Skill{}, err
	}
	valid, err := ValidateSkillFiles(files)
	if err != nil {
		return domain.Skill{}, err
	}
	existing, err := s.store.ListSkills(ctx, uid)
	if err != nil {
		return domain.Skill{}, err
	}
	replacing := false
	for _, sk := range existing {
		replacing = replacing || sk.Name == doc.Name
	}
	if !replacing && len(existing) >= maxSkills {
		return domain.Skill{}, domain.InvalidInputf("You can add at most %d skills", maxSkills)
	}
	now := s.now()
	return s.store.UpsertSkill(ctx, domain.Skill{
		UserID: uid, Name: doc.Name, Description: doc.Description, Body: doc.Body,
		Enabled: true, Files: valid, CreatedAt: now, UpdatedAt: now,
	})
}

func (s *Service) SetSkillEnabled(ctx context.Context, userID string, id uuid.UUID, enabled bool) (domain.Skill, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return domain.Skill{}, err
	}
	skill, err := s.store.SetSkillEnabled(ctx, uid, id, enabled, s.now())
	return skill, orNotFound(err, "skill")
}

func (s *Service) DeleteSkill(ctx context.Context, userID string, id uuid.UUID) error {
	uid, err := parseUser(userID)
	if err != nil {
		return err
	}
	ok, err := s.store.DeleteSkill(ctx, uid, id)
	if err != nil {
		return err
	}
	if !ok {
		return domain.NotFound("skill")
	}
	return nil
}

// ---- bot capabilities ----

// CapabilityView is what a bot can be given and what it has.
type CapabilityView struct {
	Builtins []ToolInfo
	Servers  []domain.MCPServer
	Skills   []domain.Skill
	Selected []domain.BotCapability
}

func (s *Service) Capabilities(ctx context.Context, userID string, botID uuid.UUID) (CapabilityView, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return CapabilityView{}, err
	}
	if _, err := s.bots.ByID(ctx, uid, botID); err != nil {
		return CapabilityView{}, orNotFound(err, "bot")
	}
	servers, err := s.store.ListMCPServers(ctx, uid)
	if err != nil {
		return CapabilityView{}, err
	}
	skills, err := s.store.ListSkills(ctx, uid)
	if err != nil {
		return CapabilityView{}, err
	}
	selected, err := s.store.BotCapabilities(ctx, botID)
	if err != nil {
		return CapabilityView{}, err
	}
	return CapabilityView{Builtins: BuiltinTools(), Servers: servers, Skills: skills, Selected: selected}, nil
}

// SetCapabilities replaces what the bot may use. Every reference must be a
// built-in tool or one of the caller's servers or skills.
func (s *Service) SetCapabilities(ctx context.Context, userID string, botID uuid.UUID, caps []domain.BotCapability) (CapabilityView, error) {
	view, err := s.Capabilities(ctx, userID, botID)
	if err != nil {
		return CapabilityView{}, err
	}
	if len(caps) > maxCapabilities {
		return CapabilityView{}, domain.InvalidInputf("A bot can have at most %d capabilities", maxCapabilities)
	}
	servers, skills := map[string]bool{}, map[string]bool{}
	for _, srv := range view.Servers {
		servers[srv.ID.String()] = true
	}
	for _, sk := range view.Skills {
		skills[sk.ID.String()] = true
	}
	seen := map[domain.BotCapability]bool{}
	clean := make([]domain.BotCapability, 0, len(caps))
	for _, c := range caps {
		c.Ref = strings.TrimSpace(c.Ref)
		ok := false
		switch c.Kind {
		case domain.CapabilityBuiltin:
			ok = isBuiltin(c.Ref)
		case domain.CapabilityMCP:
			ok = servers[c.Ref]
		case domain.CapabilitySkill:
			ok = skills[c.Ref]
		}
		if !ok {
			return CapabilityView{}, domain.InvalidInputf("Unknown %s capability %q", c.Kind, c.Ref)
		}
		if !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	if err := s.store.ReplaceBotCapabilities(ctx, botID, clean, s.now()); err != nil {
		return CapabilityView{}, err
	}
	view.Selected = clean
	return view, nil
}

// ForBot builds the toolbox of a run, or nil when the bot has no tools.
func (s *Service) ForBot(ctx context.Context, userID, botID uuid.UUID) (*Toolbox, error) {
	set, err := s.store.BotToolset(ctx, userID, botID)
	if err != nil {
		return nil, err
	}
	if len(set.Builtins) == 0 && len(set.Servers) == 0 && len(set.Skills) == 0 {
		return nil, nil
	}
	tb := s.newToolbox(userID, set)
	if len(tb.defs) == 0 {
		return nil, nil
	}
	return tb, nil
}
