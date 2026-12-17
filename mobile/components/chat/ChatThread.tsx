import { ChatComposer } from '@/components/chat/ChatComposer'
import { ChatMessageItem } from '@/components/chat/ChatMessageItem'
import { toast } from '@/components/ui'
import { useAuthHeaders } from '@/hooks/useAuthHeaders'
import { createChatTransport } from '@/lib/chat/client'
import { errorText, metadataOf } from '@/lib/chat/parts'
import { uploadSelectedMedia, type SelectedMediaItem } from '@/lib/media/upload'
import { SafeKeyboardAvoidingView } from '@/lib/native/safeProviders'
import { useThemeStore } from '@/stores/themeStore'
import { useChat } from '@ai-sdk/react'
import { LegendList } from '@legendapp/list/react-native'
import { chatApi, resourcesApi, type Conversation } from '@mosaic/api'
import { useQueryClient } from '@tanstack/react-query'
import type { FileUIPart, UIMessage } from 'ai'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, AppState, Pressable, StyleSheet, Text, View } from 'react-native'
import { useSafeAreaInsets } from 'react-native-safe-area-context'

interface ChatThreadProps {
  conversation: Conversation
  initialMessages: UIMessage[]
}

export function ChatThread({ conversation, initialMessages }: ChatThreadProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const insets = useSafeAreaInsets()
  const { headers } = useAuthHeaders()
  const queryClient = useQueryClient()
  const transport = useMemo(() => createChatTransport(conversation.id), [conversation.id])
  const [uploading, setUploading] = useState(false)

  const {
    messages,
    setMessages,
    sendMessage,
    regenerate,
    stop,
    resumeStream,
    status,
    error,
    clearError,
  } = useChat({
    id: conversation.id,
    messages: initialMessages,
    transport,
    resume: true,
    throttle: 50,
    onFinish: () => {
      void queryClient.invalidateQueries({ queryKey: ['memo', conversation.memoId, 'detail'] })
    },
  })
  const busy = status === 'submitted' || status === 'streaming'

  const messagesRef = useRef(messages)
  const statusRef = useRef(status)
  useEffect(() => {
    messagesRef.current = messages
    statusRef.current = status
  }, [messages, status])

  // The OS drops the response stream in the background while the run keeps
  // going on the server, so the stream is followed again on return.
  useEffect(() => {
    let resumeOnActive = false
    const subscription = AppState.addEventListener('change', next => {
      if (next === 'background') {
        if (statusRef.current === 'submitted' || statusRef.current === 'streaming') {
          resumeOnActive = true
          void stop()
        }
      } else if (next === 'active' && resumeOnActive) {
        resumeOnActive = false
        void resumeStream()
      }
    })
    return () => subscription.remove()
  }, [resumeStream, stop])

  const handleSend = useCallback(
    async (text: string, media: SelectedMediaItem[]) => {
      clearError()
      try {
        let files: FileUIPart[] = []
        if (media.length > 0) {
          setUploading(true)
          const uploaded = await uploadSelectedMedia(media, {})
          files = uploaded.map((resource, index) => ({
            type: 'file',
            mediaType: media[index]?.mimeType ?? 'image/jpeg',
            filename: media[index]?.filename,
            url: resourcesApi.getDownloadUrl(resource.id),
          }))
        }
        void sendMessage({ text: text.trim() || t('botThread.imageReplyPrompt'), files })
        return true
      } catch (err) {
        toast.error(err instanceof Error ? err.message : t('botThread.sendFailed'))
        return false
      } finally {
        setUploading(false)
      }
    },
    [clearError, sendMessage, t]
  )

  // Cancels the run on the server; closing the local stream alone leaves it running.
  const handleStop = useCallback(async () => {
    const last = messagesRef.current[messagesRef.current.length - 1]
    let runId =
      statusRef.current === 'streaming' && last?.role === 'assistant'
        ? metadataOf(last).runId
        : undefined
    if (!runId) {
      try {
        const latest = await chatApi.openConversation(conversation.memoId, conversation.bot.id)
        runId = latest.activeRunId ?? undefined
      } catch {
        // the local stop below still ends the view
      }
    }
    if (runId) await chatApi.cancelRun(runId).catch(() => undefined)
    await stop()
    // The abort chunk carries no metadata; mark the answer as the server stores it.
    setMessages(current => {
      const tail = current[current.length - 1]
      if (tail?.role !== 'assistant') return current
      return [
        ...current.slice(0, -1),
        { ...tail, metadata: { ...metadataOf(tail), status: 'interrupted' } },
      ]
    })
  }, [conversation.bot.id, conversation.memoId, setMessages, stop])

  const handleRetry = useCallback(() => {
    clearError()
    const last = messagesRef.current[messagesRef.current.length - 1]
    if (last?.role === 'user') void sendMessage()
    else void regenerate()
  }, [clearError, regenerate, sendMessage])

  const lastIndex = messages.length - 1
  // One replying indicator: the footer covers the gap before the assistant message exists,
  // and the assistant message shows its own until text or reasoning arrives.
  const awaitingAssistant = busy && messages[lastIndex]?.role !== 'assistant'
  const renderItem = useCallback(
    ({ item, index }: { item: UIMessage; index: number }) => (
      <ChatMessageItem
        message={item}
        headers={headers}
        streaming={busy && index === lastIndex}
        onRetry={!busy && index === lastIndex ? handleRetry : undefined}
      />
    ),
    [busy, handleRetry, headers, lastIndex]
  )

  return (
    // The root layout pads the screen by the top inset, which the view's layout frame leaves out.
    <SafeKeyboardAvoidingView
      behavior="padding"
      keyboardVerticalOffset={insets.top}
      style={styles.root}
    >
      {messages.length === 0 && !busy ? (
        <View style={styles.empty}>
          <Text style={[styles.emptyText, { color: theme.textTertiary }]}>
            {t('chat.emptyHint', { name: conversation.bot.name })}
          </Text>
        </View>
      ) : (
        <LegendList
          style={styles.list}
          contentContainerStyle={styles.listContent}
          data={messages}
          keyExtractor={item => item.id}
          renderItem={renderItem}
          extraData={`${busy}:${lastIndex}`}
          estimatedItemSize={96}
          // Rows keep local state (thinking disclosure), so they are not reused across messages.
          recycleItems={false}
          // Like an IM thread: a short conversation starts at the top; a long one opens at the
          // latest message and follows new output while the reader stays at the end.
          maintainScrollAtEnd
          maintainScrollAtEndThreshold={0.1}
          initialScrollAtEnd
          keyboardShouldPersistTaps="handled"
          keyboardDismissMode="interactive"
          ListFooterComponent={
            awaitingAssistant ? (
              <View style={styles.replying}>
                <ActivityIndicator size="small" color={theme.textTertiary} />
                <Text style={[styles.replyingText, { color: theme.textTertiary }]}>
                  {t('botThread.replying')}
                </Text>
              </View>
            ) : null
          }
        />
      )}
      {error && !busy ? (
        <View style={[styles.errorBar, { backgroundColor: theme.surfaceMuted }]}>
          <Text style={[styles.errorText, { color: theme.error }]} numberOfLines={2}>
            {errorText(error, t('botThread.sendFailed'))}
          </Text>
          <Pressable
            onPress={handleRetry}
            hitSlop={8}
            accessibilityRole="button"
            testID="chat-retry"
          >
            <Text style={[styles.errorAction, { color: theme.primary }]}>{t('chat.retry')}</Text>
          </Pressable>
        </View>
      ) : null}
      <ChatComposer
        busy={busy}
        uploading={uploading}
        onSend={handleSend}
        onStop={() => void handleStop()}
      />
    </SafeKeyboardAvoidingView>
  )
}

const styles = StyleSheet.create({
  root: {
    flex: 1,
  },
  list: {
    flex: 1,
  },
  listContent: {
    paddingHorizontal: 16,
    paddingTop: 12,
    paddingBottom: 8,
  },
  empty: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    padding: 32,
  },
  emptyText: {
    fontSize: 15,
    textAlign: 'center',
  },
  replying: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingVertical: 8,
  },
  replyingText: {
    fontSize: 14,
  },
  errorBar: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    marginHorizontal: 12,
    marginBottom: 8,
    paddingHorizontal: 12,
    paddingVertical: 10,
    borderRadius: 10,
  },
  errorText: {
    flex: 1,
    fontSize: 13,
  },
  errorAction: {
    fontSize: 13,
    fontWeight: '600',
  },
})
