package domain

import "github.com/google/uuid"

// MCPServer is a user's remote MCP server, reached over streamable HTTP.
type MCPServer struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	Name          string
	URL           string
	HeadersSealed []byte // sealed JSON object of request headers
	HeaderNames   []string
	Enabled       bool
	Tools         []MCPTool // the tool list from the last successful check
	LastError     *string
	CheckedAt     *int64
	CreatedAt     int64
	UpdatedAt     int64
}

// MCPTool is one tool an MCP server offers. It is stored as JSON.
type MCPTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// Skill is an uploaded Agent Skill: SKILL.md instructions plus reference files.
// Scripts are stored as text and never run.
type Skill struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Name        string
	Description string
	Body        string
	Enabled     bool
	Version     int32
	Files       []SkillFile
	CreatedAt   int64
	UpdatedAt   int64
}

// SkillFile is a reference file of a skill. Listings leave Content empty.
type SkillFile struct {
	Path    string
	Content string
	Size    int32
}

// Capability kinds a bot can be given.
const (
	CapabilityBuiltin = "builtin"
	CapabilityMCP     = "mcp"
	CapabilitySkill   = "skill"
)

// BotCapability grants a bot one built-in tool (Ref is the tool name), one MCP
// server's tools or one skill (Ref is the server or skill id).
type BotCapability struct {
	Kind string
	Ref  string
}

// BotToolset is what a bot may use in a run: its built-in tools and its
// enabled MCP servers and skills (skills without body or files).
type BotToolset struct {
	Builtins []string
	Servers  []MCPServer
	Skills   []Skill
}
