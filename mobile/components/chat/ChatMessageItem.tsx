import { toast } from '@/components/ui'
import { imagesOf, metadataOf, reasoningOf, textOf } from '@/lib/chat/parts'
import { useThemeStore } from '@/stores/themeStore'
import type { UIMessage } from 'ai'
import * as Clipboard from 'expo-clipboard'
import { Image } from 'expo-image'
import { Check, Copy, RotateCcw } from 'lucide-react-native'
import { memo, useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native'
import { ChatMarkdown } from './ChatMarkdown'
import { ChatReasoning } from './ChatReasoning'

interface ChatMessageItemProps {
  message: UIMessage
  headers: Record<string, string>
  /** The message is the one currently streaming in. */
  streaming: boolean
  /** Set on the last message once the run has ended: retries or regenerates it. */
  onRetry?: () => void
}

/** Copies text and reports it for a moment, the way chat apps swap the icon to a check. */
function useCopy(text: string) {
  const [copied, setCopied] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const copy = useCallback(async () => {
    if (!text) return false
    await Clipboard.setStringAsync(text)
    setCopied(true)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setCopied(false), 1500)
    return true
  }, [text])
  return { copied, copy }
}

function ActionButton({
  testID,
  label,
  onPress,
  children,
}: {
  testID: string
  label: string
  onPress: () => void
  children: ReactNode
}) {
  return (
    <Pressable
      testID={testID}
      onPress={onPress}
      hitSlop={6}
      accessibilityRole="button"
      accessibilityLabel={label}
      style={({ pressed }) => [styles.actionButton, pressed && styles.pressed]}
    >
      {children}
    </Pressable>
  )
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
  const { copied, copy } = useCopy(text)

  if (message.role === 'user') {
    return (
      <View testID="chat-message-user" style={[styles.row, styles.userRow]}>
        <Pressable
          onLongPress={() => {
            void copy().then(done => {
              if (done) toast.show({ type: 'success', title: t('chat.copied') })
            })
          }}
          delayLongPress={350}
          accessibilityHint={t('chat.longPressToCopy')}
          style={({ pressed }) => [
            styles.userBubble,
            { backgroundColor: theme.primary, borderRadius: theme.radius.medium },
            pressed && styles.pressed,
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
          {text ? <Text style={[styles.userText, { color: theme.onPrimary }]}>{text}</Text> : null}
        </Pressable>
      </View>
    )
  }

  const reasoning = reasoningOf(message)
  const { status, errorMessage } = metadataOf(message)
  const waiting = streaming && !text && !reasoning
  const ended = status === 'failed' || status === 'interrupted'

  return (
    <View testID="chat-message-assistant" style={styles.row}>
      {reasoning ? <ChatReasoning content={reasoning} active={streaming && !text} /> : null}
      {waiting ? (
        <View style={styles.waiting}>
          <ActivityIndicator size="small" color={theme.textTertiary} />
          <Text style={[styles.waitingText, { color: theme.textTertiary }]}>
            {t('botThread.replying')}
          </Text>
        </View>
      ) : null}
      {text ? <ChatMarkdown markdown={text} streaming={streaming} /> : null}
      {ended ? (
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
      {!streaming && text ? (
        <View style={styles.actions}>
          <ActionButton
            testID="chat-message-copy"
            label={copied ? t('chat.copied') : t('chat.copy')}
            onPress={() => void copy()}
          >
            {copied ? (
              <Check size={16} color={theme.textSecondary} />
            ) : (
              <Copy size={16} color={theme.textTertiary} />
            )}
          </ActionButton>
          {onRetry && !ended ? (
            <ActionButton
              testID="chat-message-regenerate"
              label={t('chat.regenerate')}
              onPress={onRetry}
            >
              <RotateCcw size={16} color={theme.textTertiary} />
            </ActionButton>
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
  pressed: {
    opacity: 0.7,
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
  actions: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    marginTop: 4,
    marginLeft: -6,
  },
  actionButton: {
    width: 32,
    height: 32,
    borderRadius: 16,
    alignItems: 'center',
    justifyContent: 'center',
  },
})
