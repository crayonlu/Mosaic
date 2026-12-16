import { ChatThread } from '@/components/chat/ChatThread'
import { ScreenHeader } from '@/components/ui'
import { chatKeys } from '@/lib/chat/client'
import { metadataOf } from '@/lib/chat/parts'
import { useThemeStore } from '@/stores/themeStore'
import { chatApi } from '@mosaic/api'
import { useQuery } from '@tanstack/react-query'
import type { UIMessage } from 'ai'
import { useLocalSearchParams } from 'expo-router'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native'

export default function ChatScreen() {
  const { conversationId, memoId, botId } = useLocalSearchParams<{
    conversationId: string
    memoId?: string
    botId?: string
  }>()
  const { t } = useTranslation()
  const { theme } = useThemeStore()

  const conversation = useQuery({
    queryKey: chatKeys.conversation(conversationId ?? ''),
    queryFn: () => chatApi.openConversation(memoId ?? '', botId ?? ''),
    enabled: Boolean(conversationId && memoId && botId),
  })
  // Seeds useChat once; from then on the chat owns the messages.
  const history = useQuery({
    queryKey: chatKeys.messages(conversationId ?? ''),
    queryFn: () => chatApi.getMessages(conversationId ?? ''),
    enabled: Boolean(conversationId),
    staleTime: Infinity,
    gcTime: 0,
  })

  const activeRunId = conversation.data?.activeRunId
  const initialMessages = useMemo(() => {
    const list = (history.data ?? []) as unknown as UIMessage[]
    const last = list[list.length - 1]
    // A live run is replayed from its start on resume, which brings its partial answer back.
    if (activeRunId && last?.role === 'assistant' && metadataOf(last).status === 'streaming') {
      return list.slice(0, -1)
    }
    return list
  }, [activeRunId, history.data])

  const failed = conversation.isError || history.isError || !memoId || !botId
  const ready = conversation.data && history.data

  return (
    <View testID="chat-screen" style={[styles.container, { backgroundColor: theme.background }]}>
      <ScreenHeader showBack title={conversation.data?.bot.name ?? ''} showBorder />
      {failed ? (
        <View style={styles.center}>
          <Text style={[styles.message, { color: theme.textSecondary }]}>
            {t('chat.loadFailed')}
          </Text>
          <Pressable
            onPress={() => {
              void conversation.refetch()
              void history.refetch()
            }}
            hitSlop={8}
            accessibilityRole="button"
          >
            <Text style={[styles.action, { color: theme.primary }]}>{t('chat.retry')}</Text>
          </Pressable>
        </View>
      ) : ready ? (
        <ChatThread
          key={conversation.data.id}
          conversation={conversation.data}
          initialMessages={initialMessages}
        />
      ) : (
        <View style={styles.center}>
          <ActivityIndicator color={theme.textTertiary} />
        </View>
      )}
    </View>
  )
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  center: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    gap: 12,
  },
  message: {
    fontSize: 15,
  },
  action: {
    fontSize: 15,
    fontWeight: '600',
  },
})
