// Agent tools: remote MCP servers, uploaded skills and the capabilities a bot
// may use in conversations.

export interface MCPTool {
  name: string
  description: string
  inputSchema?: Record<string, unknown>
}

export interface MCPServer {
  id: string
  name: string
  url: string
  /** Names of the stored request headers. Values are write-only. */
  headerNames: string[]
  enabled: boolean
  /** Tool list from the last successful check. */
  tools: MCPTool[]
  lastError: string | null
  checkedAt: number | null
  createdAt: number
  updatedAt: number
}

export interface CreateMCPServerRequest {
  name: string
  /** Streamable HTTP endpoint; https and a public address are required. */
  url: string
  /** Replaces the stored headers when present. */
  headers?: Record<string, string>
  enabled?: boolean
}

export type UpdateMCPServerRequest = Partial<CreateMCPServerRequest>

export interface SkillFileInfo {
  path: string
  size: number
}

export interface Skill {
  id: string
  name: string
  description: string
  enabled: boolean
  version: number
  files: SkillFileInfo[]
  /** SKILL.md instructions; present on get and upload. */
  body?: string
  createdAt: number
  updatedAt: number
}

export interface UploadSkillRequest {
  /** SKILL.md with name and description frontmatter. */
  markdown: string
  files?: { path: string; content: string }[]
}

export type BotCapabilityKind = 'builtin' | 'mcp' | 'skill'

export interface BotCapability {
  kind: BotCapabilityKind
  /** Built-in tool name, or MCP server or skill id. */
  ref: string
}

export interface BotCapabilities {
  builtins: { name: string; description: string }[]
  servers: {
    id: string
    name: string
    enabled: boolean
    toolCount: number
    lastError: string | null
  }[]
  skills: { id: string; name: string; description: string; enabled: boolean }[]
  selected: BotCapability[]
}

export interface SetBotCapabilitiesRequest {
  capabilities: BotCapability[]
}
