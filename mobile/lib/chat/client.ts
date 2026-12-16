import { apiClient, chatApi } from '@mosaic/api'
import type { QueryClient } from '@tanstack/react-query'
import { DefaultChatTransport, type UIMessage } from 'ai'
import { fetch as expoFetch } from 'expo/fetch'
import { router } from 'expo-router'

// expo/fetch exposes response bodies as streams; React Native's fetch buffers
// them, which would hold back the chat transport and SSE notifications.
apiClient.setFetch(expoFetch as unknown as typeof globalThis.fetch)

export const chatKeys = {
  conversation: (id: string) => ['conversation', id] as const,
  messages: (id: string) => ['conversation', id, 'messages'] as const,
}

export function createChatTransport(conversationId: string) {
  const base = chatApi.conversationPath(conversationId)
  return new DefaultChatTransport<UIMessage>({
    api: `${base}/chat`,
    fetch: apiClient.authorizedFetch as unknown as typeof globalThis.fetch,
    // The server owns the history, so each request carries only the newest message.
    prepareSendMessagesRequest: ({ id, messages, trigger, messageId }) => ({
      body: { id, trigger, messageId, message: messages[messages.length - 1] },
    }),
    prepareReconnectToStreamRequest: () => ({ api: `${base}/stream` }),
  })
}

/** Ensures the memo's conversation with the bot exists and opens it. */
export async function openBotChat(queryClient: QueryClient, memoId: string, botId: string) {
  const conversation = await chatApi.openConversation(memoId, botId)
  queryClient.setQueryData(chatKeys.conversation(conversation.id), conversation)
  router.push({
    pathname: '/chat/[conversationId]',
    params: { conversationId: conversation.id, memoId, botId },
  })
}
