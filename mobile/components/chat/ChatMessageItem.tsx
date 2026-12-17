import { ThinkingDisclosure } from '@/components/bot/ThinkingDisclosure'
import { imagesOf, metadataOf, reasoningOf, textOf } from '@/lib/chat/parts'
import { useThemeStore } from '@/stores/themeStore'
import type { UIMessage } from 'ai'
import { Image } from 'expo-image'
import { memo } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native'
import { ChatMarkdown } from './ChatMarkdown'

interface ChatMessageItemProps {
  message: UIMessage
  headers: Record<string, string>
  /** The message is the one currently streaming in. */
  streaming: boolean
  onRetry?: () => void
}

export const ChatMessageItem = memo(function ChatMessageItem({
  message,
  headers,
  streaming,
  onRetry,
}: ChatMessageItemProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const text = textOf(message)
  const images = imagesOf(message)

  if (message.role === 'user') {
    return (
      <View testID="chat-message-user" style={[styles.row, styles.userRow]}>
        <View
          style={[
            styles.userBubble,
            { backgroundColor: theme.primary, borderRadius: theme.radius.medium },
          ]}
        >
          {images.length > 0 ? (
            <View style={styles.images}>
              {images.map(image => (
                <Image
                  key={image.key}
                  source={{ uri: image.uri, headers }}
                  style={styles.image}
                  contentFit="cover"
                  transition={150}
                />
              ))}
            </View>
          ) : null}
          {text ? (
            <Text selectable style={[styles.userText, { color: theme.onPrimary }]}>
              {text}
            </Text>
          ) : null}
        </View>
      </View>
    )
  }

  const reasoning = reasoningOf(message)
  const { status, errorMessage } = metadataOf(message)
  const waiting = streaming && !text && !reasoning

  return (
    <View testID="chat-message-assistant" style={styles.row}>
      {reasoning ? <ThinkingDisclosure content={reasoning} /> : null}
      {waiting ? (
        <View style={styles.waiting}>
          <ActivityIndicator size="small" color={theme.textTertiary} />
          <Text style={[styles.waitingText, { color: theme.textTertiary }]}>
            {t('botThread.replying')}
          </Text>
        </View>
      ) : null}
      {text ? <ChatMarkdown markdown={text} streaming={streaming} /> : null}
      {status === 'failed' || status === 'interrupted' ? (
        <View style={styles.notice}>
          <Text
            style={[
              styles.noticeText,
              { color: status === 'failed' ? theme.error : theme.textTertiary },
            ]}
          >
            {status === 'failed' ? errorMessage || t('chat.failed') : t('chat.interrupted')}
          </Text>
          {onRetry ? (
            <Pressable
              onPress={onRetry}
              hitSlop={8}
              accessibilityRole="button"
              testID="chat-message-retry"
            >
              <Text style={[styles.noticeAction, { color: theme.primary }]}>{t('chat.retry')}</Text>
            </Pressable>
          ) : null}
        </View>
      ) : null}
    </View>
  )
})

const styles = StyleSheet.create({
  row: {
    marginVertical: 6,
  },
  userRow: {
    alignItems: 'flex-end',
  },
  userBubble: {
    maxWidth: '85%',
    paddingHorizontal: 12,
    paddingVertical: 8,
    gap: 6,
  },
  userText: {
    fontSize: 16,
    lineHeight: 22,
  },
  images: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    gap: 4,
  },
  image: {
    width: 96,
    height: 96,
    borderRadius: 8,
  },
  waiting: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
    paddingVertical: 4,
  },
  waitingText: {
    fontSize: 14,
  },
  notice: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 12,
    marginTop: 6,
  },
  noticeText: {
    fontSize: 13,
  },
  noticeAction: {
    fontSize: 13,
    fontWeight: '600',
  },
})
