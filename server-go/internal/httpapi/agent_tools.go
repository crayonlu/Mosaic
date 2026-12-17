package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
	"github.com/crayonlu/mosaic/server-go/internal/tools"
)

// maxAgentToolBody bounds skill uploads (SKILL.md plus reference files).
const maxAgentToolBody = 2 << 20

// registerAgentToolRoutes mounts MCP servers, skills and bot capabilities.
func registerAgentToolRoutes(r chi.Router, svc *tools.Service) {
	serve(r, "/mcp-servers", map[string]http.HandlerFunc{
		http.MethodGet:  userJSON(listMCPServers(svc)),
		http.MethodPost: userJSON(createMCPServer(svc)),
	})
	serve(r, "/mcp-servers/{id}", map[string]http.HandlerFunc{
		http.MethodPut:    userJSON(updateMCPServer(svc)),
		http.MethodDelete: userJSON(deleteMCPServer(svc)),
	})
	serve(r, "/mcp-servers/{id}/refresh", map[string]http.HandlerFunc{
		http.MethodPost: userJSON(refreshMCPServer(svc)),
	})
	serve(r, "/skills", map[string]http.HandlerFunc{
		http.MethodGet:  userJSON(listSkills(svc)),
		http.MethodPost: userJSON(uploadSkill(svc)),
	})
	serve(r, "/skills/{id}", map[string]http.HandlerFunc{
		http.MethodGet:    userJSON(getSkill(svc)),
		http.MethodPatch:  userJSON(patchSkill(svc)),
		http.MethodDelete: userJSON(deleteSkill(svc)),
	})
	serve(r, "/bots/{id}/capabilities", map[string]http.HandlerFunc{
		http.MethodGet: userJSON(getCapabilities(svc)),
		http.MethodPut: userJSON(setCapabilities(svc)),
	})
}

// userHandler answers with a status and an optional JSON body.
type userHandler func(r *http.Request, userID string) (int, any, error)

func userJSON(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := callerID(r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxAgentToolBody)
		}
		status, body, err := h(r, userID)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if body == nil {
			w.WriteHeader(status)
			return
		}
		WriteJSON(w, status, body)
	}
}

// ---- DTOs ----

type mcpToolDTO struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type mcpServerResponse struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	URL         string       `json:"url"`
	HeaderNames []string     `json:"headerNames"`
	Enabled     bool         `json:"enabled"`
	Tools       []mcpToolDTO `json:"tools"`
	LastError   *string      `json:"lastError"`
	CheckedAt   *int64       `json:"checkedAt"`
	CreatedAt   int64        `json:"createdAt"`
	UpdatedAt   int64        `json:"updatedAt"`
}

func toMCPServerResponse(s domain.MCPServer) mcpServerResponse {
	toolsOut := make([]mcpToolDTO, 0, len(s.Tools))
	for _, t := range s.Tools {
		toolsOut = append(toolsOut, mcpToolDTO{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}
	names := s.HeaderNames
	if names == nil {
		names = []string{}
	}
	return mcpServerResponse{
		ID: s.ID.String(), Name: s.Name, URL: s.URL, HeaderNames: names, Enabled: s.Enabled,
		Tools: toolsOut, LastError: s.LastError, CheckedAt: s.CheckedAt,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

// mcpServerRequest creates or updates a server. Headers replace the stored
// ones when present; values are write-only and never returned.
type mcpServerRequest struct {
	Name    string             `json:"name"`
	URL     string             `json:"url"`
	Headers *map[string]string `json:"headers"`
	Enabled *bool              `json:"enabled"`
}

func (req mcpServerRequest) input() tools.MCPServerInput {
	return tools.MCPServerInput{Name: req.Name, URL: req.URL, Headers: req.Headers, Enabled: req.Enabled}
}

type skillFileDTO struct {
	Path string `json:"path"`
	Size int32  `json:"size"`
}

type skillResponse struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Enabled     bool           `json:"enabled"`
	Version     int32          `json:"version"`
	Files       []skillFileDTO `json:"files"`
	Body        *string        `json:"body,omitempty"`
	CreatedAt   int64          `json:"createdAt"`
	UpdatedAt   int64          `json:"updatedAt"`
}

func toSkillResponse(s domain.Skill, withBody bool) skillResponse {
	files := make([]skillFileDTO, 0, len(s.Files))
	for _, f := range s.Files {
		files = append(files, skillFileDTO{Path: f.Path, Size: f.Size})
	}
	out := skillResponse{
		ID: s.ID.String(), Name: s.Name, Description: s.Description, Enabled: s.Enabled,
		Version: s.Version, Files: files, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
	if withBody {
		body := s.Body
		out.Body = &body
	}
	return out
}

type uploadSkillRequest struct {
	Markdown string `json:"markdown"`
	Files    []struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	} `json:"files"`
}

type patchSkillRequest struct {
	Enabled *bool `json:"enabled"`
}

type capabilityDTO struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

type builtinToolDTO struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type capabilityServerDTO struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Enabled   bool    `json:"enabled"`
	ToolCount int     `json:"toolCount"`
	LastError *string `json:"lastError"`
}

type capabilitySkillDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type capabilitiesResponse struct {
	Builtins []builtinToolDTO      `json:"builtins"`
	Servers  []capabilityServerDTO `json:"servers"`
	Skills   []capabilitySkillDTO  `json:"skills"`
	Selected []capabilityDTO       `json:"selected"`
}

func toCapabilitiesResponse(v tools.CapabilityView) capabilitiesResponse {
	out := capabilitiesResponse{
		Builtins: make([]builtinToolDTO, 0, len(v.Builtins)),
		Servers:  make([]capabilityServerDTO, 0, len(v.Servers)),
		Skills:   make([]capabilitySkillDTO, 0, len(v.Skills)),
		Selected: make([]capabilityDTO, 0, len(v.Selected)),
	}
	for _, b := range v.Builtins {
		out.Builtins = append(out.Builtins, builtinToolDTO{Name: b.Name, Description: b.Description})
	}
	for _, s := range v.Servers {
		out.Servers = append(out.Servers, capabilityServerDTO{
			ID: s.ID.String(), Name: s.Name, Enabled: s.Enabled, ToolCount: len(s.Tools), LastError: s.LastError,
		})
	}
	for _, s := range v.Skills {
		out.Skills = append(out.Skills, capabilitySkillDTO{
			ID: s.ID.String(), Name: s.Name, Description: s.Description, Enabled: s.Enabled,
		})
	}
	for _, c := range v.Selected {
		out.Selected = append(out.Selected, capabilityDTO{Kind: c.Kind, Ref: c.Ref})
	}
	return out
}

type setCapabilitiesRequest struct {
	Capabilities []capabilityDTO `json:"capabilities"`
}

// ---- handlers ----

func listMCPServers(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		servers, err := svc.ListServers(r.Context(), userID)
		if err != nil {
			return 0, nil, err
		}
		out := make([]mcpServerResponse, 0, len(servers))
		for _, s := range servers {
			out = append(out, toMCPServerResponse(s))
		}
		return http.StatusOK, out, nil
	}
}

func createMCPServer(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		var req mcpServerRequest
		if err := decodeJSON(r, &req); err != nil {
			return 0, nil, err
		}
		srv, err := svc.CreateServer(r.Context(), userID, req.input())
		if err != nil {
			return 0, nil, err
		}
		return http.StatusCreated, toMCPServerResponse(srv), nil
	}
}

func updateMCPServer(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		var req mcpServerRequest
		if err := decodeJSON(r, &req); err != nil {
			return 0, nil, err
		}
		srv, err := svc.UpdateServer(r.Context(), userID, id, req.input())
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toMCPServerResponse(srv), nil
	}
}

func deleteMCPServer(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusNoContent, nil, svc.DeleteServer(r.Context(), userID, id)
	}
}

func refreshMCPServer(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		srv, err := svc.RefreshServer(r.Context(), userID, id)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toMCPServerResponse(srv), nil
	}
}

func listSkills(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		skills, err := svc.ListSkills(r.Context(), userID)
		if err != nil {
			return 0, nil, err
		}
		out := make([]skillResponse, 0, len(skills))
		for _, s := range skills {
			out = append(out, toSkillResponse(s, false))
		}
		return http.StatusOK, out, nil
	}
}

func uploadSkill(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		var req uploadSkillRequest
		if err := decodeJSON(r, &req); err != nil {
			return 0, nil, err
		}
		files := make([]tools.SkillFileInput, 0, len(req.Files))
		for _, f := range req.Files {
			files = append(files, tools.SkillFileInput{Path: f.Path, Content: f.Content})
		}
		skill, err := svc.UploadSkill(r.Context(), userID, req.Markdown, files)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusCreated, toSkillResponse(skill, true), nil
	}
}

func getSkill(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		skill, err := svc.GetSkill(r.Context(), userID, id)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toSkillResponse(skill, true), nil
	}
}

func patchSkill(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		var req patchSkillRequest
		if err := decodeJSON(r, &req); err != nil {
			return 0, nil, err
		}
		if req.Enabled == nil {
			return 0, nil, domain.InvalidInput("enabled is required")
		}
		skill, err := svc.SetSkillEnabled(r.Context(), userID, id, *req.Enabled)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toSkillResponse(skill, false), nil
	}
}

func deleteSkill(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusNoContent, nil, svc.DeleteSkill(r.Context(), userID, id)
	}
}

func getCapabilities(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		view, err := svc.Capabilities(r.Context(), userID, id)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toCapabilitiesResponse(view), nil
	}
}

func setCapabilities(svc *tools.Service) userHandler {
	return func(r *http.Request, userID string) (int, any, error) {
		id, err := pathIDParam(r)
		if err != nil {
			return 0, nil, err
		}
		var req setCapabilitiesRequest
		if err := decodeJSON(r, &req); err != nil {
			return 0, nil, err
		}
		caps := make([]domain.BotCapability, 0, len(req.Capabilities))
		for _, c := range req.Capabilities {
			caps = append(caps, domain.BotCapability{Kind: c.Kind, Ref: c.Ref})
		}
		view, err := svc.SetCapabilities(r.Context(), userID, id, caps)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, toCapabilitiesResponse(view), nil
	}
}
