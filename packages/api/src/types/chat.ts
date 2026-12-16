import type { BotSummary } from './bots'

/** One UIMessage part as stored by the server (AI SDK shape). */
export interface ChatPart {
  type: string
  [key: string]: unknown
}

export type ChatMessageStatus = 'streaming' | 'completed' | 'interrupted' | 'failed'

export interface ChatMessageMetadata {
  status?: ChatMessageStatus
  createdAt?: number
  errorMessage?: string
  clientMessageId?: string
  finishReason?: string
  runId?: string
  botId?: string
  [key: string]: unknown
}

/** A stored conversation turn, compatible with the AI SDK UIMessage. */
export interface ChatMessage {
  id: string
  role: 'user' | 'assistant' | 'system'
  parts: ChatPart[]
  metadata?: ChatMessageMetadata
}

export interface Conversation {
  id: string
  memoId: string
  bot: BotSummary
  revisionNumber: number | null
  activeRunId: string | null
  lastMessageAt: number
  createdAt: number
  lastMessage: ChatMessage | null
}

export type RunStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'interrupted'

/** Notification sent on /api/stream and /admin/api/stream. */
export interface RunUpdatedEvent {
  type: 'run.updated'
  runId: string
  conversationId: string
  memoId: string
  botId: string
  trigger: 'user' | 'auto' | 'regenerate'
  status: RunStatus
}

export type ChatNotification = RunUpdatedEvent | { type: string; [key: string]: unknown }
