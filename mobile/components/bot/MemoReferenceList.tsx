import { useThemeStore } from '@/stores/themeStore'
import { FileText } from 'lucide-react-native'
import dayjs from 'dayjs'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, StyleSheet, Text, TouchableOpacity, View } from 'react-native'
import type { MemoryContext, RetrievedMemoItem } from '@mosaic/api'

interface MemoReferenceListProps {
  contexts?: Record<string, MemoryContext>
  isLoading: boolean
  onMemoNavigate?: (memoId: string) => void
}

export function MemoReferenceList({ contexts, isLoading, onMemoNavigate }: MemoReferenceListProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()

  const rows = useMemo(() => {
    const merged = new Map<string, RetrievedMemoItem>()
    for (const context of Object.values(contexts ?? {})) {
      for (const memo of context.retrievedMemos) {
        if (!merged.has(memo.id)) merged.set(memo.id, memo)
      }
    }
    return Array.from(merged.values()).sort(
      (a, b) => b.score - a.score || b.createdAt - a.createdAt
    )
  }, [contexts])

  if (isLoading) {
    return (
      <View style={styles.empty}>
        <ActivityIndicator color={theme.textSecondary} />
        <Text style={[styles.emptyText, { color: theme.textSecondary }]}>
          {t('botReply.referenceLoading')}
        </Text>
      </View>
    )
  }

  if (rows.length === 0) {
    return (
      <View style={styles.empty}>
        <FileText size={20} color={theme.textTertiary} />
        <Text style={[styles.emptyText, { color: theme.textSecondary }]}>
          {t('botReply.referenceEmpty')}
        </Text>
      </View>
    )
  }

  return (
    <View style={styles.list}>
      {rows.map(memo => (
        <TouchableOpacity
          key={memo.id}
          onPress={() => onMemoNavigate?.(memo.id)}
          activeOpacity={0.7}
          style={styles.row}
        >
          <Text style={[styles.excerpt, { color: theme.text }]} numberOfLines={2}>
            {memo.excerpt}
          </Text>
          <Text style={[styles.date, { color: theme.textTertiary }]}>
            {dayjs(memo.createdAt).format(t('botReply.dateFormat'))}
          </Text>
        </TouchableOpacity>
      ))}
    </View>
  )
}

const styles = StyleSheet.create({
  list: { paddingHorizontal: 16, paddingBottom: 8 },
  row: { paddingVertical: 8 },
  excerpt: { fontSize: 14, lineHeight: 20 },
  date: { fontSize: 11, marginTop: 4 },
  empty: {
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 16,
    paddingVertical: 24,
    gap: 8,
  },
  emptyText: { fontSize: 13 },
})
