import { createParser } from 'eventsource-parser'
import { apiClient } from './client'
import type { ChatMessage, ChatNotification, Conversation } from './types'

export const chatApi = {
  listConversations(memoId: string): Promise<Conversation[]> {
    return apiClient.get<Conversation[]>(`/api/memos/${memoId}/conversations`)
  },

  openConversation(memoId: string, botId: string): Promise<Conversation> {
    return apiClient.post<Conversation>(`/api/memos/${memoId}/conversations`, { botId })
  },

  getMessages(
    conversationId: string,
    options: { before?: number; limit?: number } = {}
  ): Promise<ChatMessage[]> {
    return apiClient.get<ChatMessage[]>(`/api/conversations/${conversationId}/messages`, {
      before: options.before,
      limit: options.limit,
    })
  },

  cancelRun(runId: string): Promise<void> {
    return apiClient.post<void>(`/api/runs/${runId}/cancel`)
  },

  /** Base path for the AI SDK chat transport: POST {base}/chat, GET {base}/stream. */
  conversationPath(conversationId: string): string {
    return `/api/conversations/${conversationId}`
  },
}

export interface SubscribeOptions {
  onEvent: (event: ChatNotification) => void
  onOpen?: () => void
  onError?: (error: unknown) => void
  /** First reconnect delay; doubles up to maxDelayMs, with jitter. */
  initialDelayMs?: number
  maxDelayMs?: number
}

/**
 * Follows a server-sent notification stream (/api/stream, /admin/api/stream),
 * reconnecting with backoff until the returned function is called. A 401/403
 * that survives the token refresh stops the subscription.
 */
export function subscribeEvents(path: string, options: SubscribeOptions): () => void {
  const { onEvent, onOpen, onError, initialDelayMs = 1000, maxDelayMs = 30_000 } = options
  let stopped = false
  let controller: AbortController | null = null
  let timer: ReturnType<typeof setTimeout> | null = null
  let delay = initialDelayMs

  const scheduleReconnect = () => {
    if (stopped) return
    const jitter = delay * (0.5 + Math.random() * 0.5)
    timer = setTimeout(connect, jitter)
    delay = Math.min(delay * 2, maxDelayMs)
  }

  const connect = async () => {
    if (stopped) return
    controller = new AbortController()
    try {
      const response = await apiClient.authorizedFetch(path, {
        headers: { Accept: 'text/event-stream' },
        signal: controller.signal,
      })
      if (response.status === 401 || response.status === 403) {
        stopped = true
        onError?.({ error: 'Unauthorized', status: response.status })
        return
      }
      if (!response.ok || !response.body) {
        throw { error: `Stream failed (${response.status})`, status: response.status }
      }
      delay = initialDelayMs
      onOpen?.()

      const parser = createParser({
        onEvent: message => {
          if (!message.data) return
          try {
            onEvent(JSON.parse(message.data) as ChatNotification)
          } catch {
            // ignore malformed notifications
          }
        },
      })
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      for (;;) {
        const { value, done } = await reader.read()
        if (done) break
        parser.feed(decoder.decode(value, { stream: true }))
      }
    } catch (error) {
      if (stopped) return
      onError?.(error)
    }
    scheduleReconnect()
  }

  void connect()

  return () => {
    stopped = true
    if (timer) clearTimeout(timer)
    controller?.abort()
  }
}
