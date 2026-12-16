// Phase 0 spike (not shipped): AI SDK useChat + expo/fetch + LegendList + enriched-markdown
// against the local Go spike server. Open with mosaic://spike-chat.
import { useChat } from '@ai-sdk/react'
import { LegendList, type LegendListRef } from '@legendapp/list/react-native'
import { DefaultChatTransport, type UIMessage } from 'ai'
import { fetch as expoFetch } from 'expo/fetch'
import { useLocalSearchParams } from 'expo-router'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Platform, Pressable, StyleSheet, Text, View } from 'react-native'
import { EnrichedMarkdownText } from 'react-native-enriched-markdown'
import { useSafeAreaInsets } from 'react-native-safe-area-context'
import { buildEnrichedMarkdownStyle } from '@/lib/markdown/enrichedMarkdownStyle'
import { useThemeStore } from '@/stores/themeStore'

const BASE = Platform.OS === 'android' ? 'http://10.0.2.2:19001' : 'http://127.0.0.1:19001'

function textOf(message: UIMessage) {
  return message.parts
    .filter(part => part.type === 'text')
    .map(part => (part as { text: string }).text)
    .join('')
}

function reasoningOf(message: UIMessage) {
  return message.parts
    .filter(part => part.type === 'reasoning')
    .map(part => (part as { text: string }).text)
    .join('')
}

export default function SpikeChatScreen() {
  const insets = useSafeAreaInsets()
  const { theme } = useThemeStore()
  const markdownStyle = useMemo(() => buildEnrichedMarkdownStyle(theme), [theme])
  const listRef = useRef<LegendListRef>(null)
  const [chatId] = useState(() => `spike-${Date.now()}`)
  const sentAt = useRef(0)
  const [firstTokenMs, setFirstTokenMs] = useState<number | null>(null)
  const [chunks, setChunks] = useState(0)
  const [lastError, setLastError] = useState('')

  const transport = useMemo(
    () =>
      new DefaultChatTransport<UIMessage>({
        api: `${BASE}/api/chat`,
        fetch: expoFetch as unknown as typeof globalThis.fetch,
      }),
    []
  )

  const { messages, sendMessage, stop, resumeStream, status } = useChat({
    id: chatId,
    transport,
    experimental_throttle: 50,
    onData: () => setChunks(n => n + 1),
    onError: error => setLastError(String(error?.message ?? error)),
  })

  const params = useLocalSearchParams<{ flavor?: string }>()
  const flavor = params.flavor === 'github' ? 'github' : 'commonmark'
  const [perf, setPerf] = useState('-')

  // JS-thread frame monitor while a response streams: total frames, frames whose gap
  // exceeded 34ms (a dropped frame at 60Hz), and the longest gap.
  useEffect(() => {
    if (status !== 'streaming') return
    let frames = 0
    let slow = 0
    let maxGap = 0
    let last = performance.now()
    let id = 0
    const tick = () => {
      const now = performance.now()
      const gap = now - last
      last = now
      frames++
      if (gap > 34) slow++
      if (gap > maxGap) maxGap = gap
      id = requestAnimationFrame(tick)
    }
    id = requestAnimationFrame(tick)
    return () => {
      cancelAnimationFrame(id)
      setPerf(`frames=${frames} slow=${slow} maxGap=${Math.round(maxGap)}ms`)
    }
  }, [status])

  const last = messages[messages.length - 1]
  const lastText = last?.role === 'assistant' ? textOf(last) : ''
  const hasAssistantText = lastText.length > 0
  useEffect(() => {
    if (!hasAssistantText || firstTokenMs !== null || sentAt.current <= 0) return
    const elapsed = Math.round(performance.now() - sentAt.current)
    queueMicrotask(() => setFirstTokenMs(elapsed))
  }, [hasAssistantText, firstTokenMs])

  const send = () => {
    setFirstTokenMs(null)
    setChunks(0)
    setLastError('')
    sentAt.current = performance.now()
    void sendMessage({ text: '你好，测试流式' })
  }

  return (
    <View style={[styles.container, { paddingTop: insets.top, paddingBottom: insets.bottom }]}>
      <View style={styles.toolbar}>
        <Btn id="spike-send" label="Send" onPress={send} />
        <Btn id="spike-stop" label="Disconnect" onPress={() => void stop()} />
        <Btn id="spike-resume" label="Resume" onPress={() => void resumeStream()} />
      </View>
      <Text testID="spike-status" style={styles.meta}>
        {`status=${status} messages=${messages.length} firstTokenMs=${firstTokenMs ?? '-'} ` +
          `textLen=${[...lastText].length} error=${lastError || '-'}`}
      </Text>
      <Text testID="spike-perf" style={styles.meta}>
        {`flavor=${flavor} perf=${perf}`}
      </Text>
      <Text testID="spike-last-text" style={styles.meta} numberOfLines={2}>
        {lastText}
      </Text>
      <LegendList
        ref={listRef}
        style={styles.list}
        data={messages}
        keyExtractor={item => item.id}
        alignItemsAtEnd
        maintainScrollAtEnd
        maintainScrollAtEndThreshold={0.1}
        estimatedItemSize={80}
        renderItem={({ item }) => (
          <View style={[styles.bubble, item.role === 'user' ? styles.user : styles.assistant]}>
            {item.role === 'assistant' && reasoningOf(item) ? (
              <Text style={styles.reasoning}>{reasoningOf(item)}</Text>
            ) : null}
            {item.role === 'assistant' ? (
              <EnrichedMarkdownText
                markdown={textOf(item)}
                flavor={flavor}
                markdownStyle={markdownStyle}
                streamingAnimation
              />
            ) : (
              <Text style={styles.userText}>{textOf(item)}</Text>
            )}
          </View>
        )}
      />
      <Text style={styles.meta}>{`chunks(data parts)=${chunks}`}</Text>
    </View>
  )
}

function Btn({ id, label, onPress }: { id: string; label: string; onPress: () => void }) {
  return (
    <Pressable testID={id} onPress={onPress} style={styles.btn}>
      <Text style={styles.btnText}>{label}</Text>
    </Pressable>
  )
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: '#f7f4ee' },
  toolbar: { flexDirection: 'row', gap: 8, padding: 12 },
  btn: { backgroundColor: '#8a5a2b', paddingHorizontal: 14, paddingVertical: 10, borderRadius: 8 },
  btnText: { color: '#fff', fontWeight: '600' },
  meta: { paddingHorizontal: 12, fontSize: 12, color: '#555' },
  list: { flex: 1 },
  bubble: { marginHorizontal: 12, marginVertical: 6, padding: 12, borderRadius: 12 },
  user: { alignSelf: 'flex-end', backgroundColor: '#8a5a2b' },
  assistant: { alignSelf: 'stretch', backgroundColor: '#fff' },
  userText: { color: '#fff' },
  reasoning: { color: '#999', fontSize: 12, marginBottom: 6 },
})
