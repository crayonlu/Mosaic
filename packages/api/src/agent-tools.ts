import { apiClient } from './client'
import type {
  BotCapabilities,
  CreateMCPServerRequest,
  MCPServer,
  SetBotCapabilitiesRequest,
  Skill,
  UpdateMCPServerRequest,
  UploadSkillRequest,
} from './types'

export const agentToolsApi = {
  listMCPServers(): Promise<MCPServer[]> {
    return apiClient.get<MCPServer[]>('/api/mcp-servers')
  },

  createMCPServer(data: CreateMCPServerRequest): Promise<MCPServer> {
    return apiClient.post<MCPServer>('/api/mcp-servers', data)
  },

  updateMCPServer(id: string, data: UpdateMCPServerRequest): Promise<MCPServer> {
    return apiClient.put<MCPServer>(`/api/mcp-servers/${id}`, data)
  },

  deleteMCPServer(id: string): Promise<void> {
    return apiClient.delete<void>(`/api/mcp-servers/${id}`)
  },

  refreshMCPServer(id: string): Promise<MCPServer> {
    return apiClient.post<MCPServer>(`/api/mcp-servers/${id}/refresh`)
  },

  listSkills(): Promise<Skill[]> {
    return apiClient.get<Skill[]>('/api/skills')
  },

  getSkill(id: string): Promise<Skill> {
    return apiClient.get<Skill>(`/api/skills/${id}`)
  },

  uploadSkill(data: UploadSkillRequest): Promise<Skill> {
    return apiClient.post<Skill>('/api/skills', data)
  },

  setSkillEnabled(id: string, enabled: boolean): Promise<Skill> {
    return apiClient.patch<Skill>(`/api/skills/${id}`, { enabled })
  },

  deleteSkill(id: string): Promise<void> {
    return apiClient.delete<void>(`/api/skills/${id}`)
  },

  getBotCapabilities(botId: string): Promise<BotCapabilities> {
    return apiClient.get<BotCapabilities>(`/api/bots/${botId}/capabilities`)
  },

  setBotCapabilities(botId: string, data: SetBotCapabilitiesRequest): Promise<BotCapabilities> {
    return apiClient.put<BotCapabilities>(`/api/bots/${botId}/capabilities`, data)
  },
}
