import { useThemeStore } from '@/stores/themeStore'
import { FileText, X } from 'lucide-react-native'
import dayjs from 'dayjs'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ActivityIndicator,
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TouchableOpacity,
  View,
} from 'react-native'
import { useSafeAreaInsets } from 'react-native-safe-area-context'
import type { MemoryContext, RetrievedMemoItem } from '@mosaic/api'

interface MemoReferenceSheetProps {
  visible: boolean
  contexts?: Record<string, MemoryContext>
  isLoading: boolean
  onClose: () => void
  onMemoNavigate?: (memoId: string) => void
}

export function MemoReferenceSheet({
  visible,
  contexts,
  isLoading,
  onClose,
  onMemoNavigate,
}: MemoReferenceSheetProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const insets = useSafeAreaInsets()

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

  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <View style={styles.overlay}>
        <Pressable style={StyleSheet.absoluteFill} onPress={onClose} />
        <View
          style={[
            styles.sheet,
            { backgroundColor: theme.background, paddingBottom: insets.bottom + 16 },
          ]}
        >
          <View style={styles.header}>
            <Text style={[styles.title, { color: theme.text }]}>
              {t('botReply.referenceTitle')}
            </Text>
            <Text style={[styles.count, { color: theme.textSecondary }]}>
              {t('botReply.referenceCount', { count: rows.length })}
            </Text>
            <TouchableOpacity onPress={onClose} hitSlop={8} accessibilityRole="button">
              <X size={18} color={theme.textSecondary} />
            </TouchableOpacity>
          </View>

          {isLoading ? (
            <View style={styles.empty}>
              <ActivityIndicator color={theme.textSecondary} />
              <Text style={[styles.emptyText, { color: theme.textSecondary }]}>
                {t('botReply.referenceLoading')}
              </Text>
            </View>
          ) : rows.length === 0 ? (
            <View style={styles.empty}>
              <FileText size={20} color={theme.textTertiary} />
              <Text style={[styles.emptyText, { color: theme.textSecondary }]}>
                {t('botReply.referenceEmpty')}
              </Text>
            </View>
          ) : (
            <ScrollView showsVerticalScrollIndicator contentContainerStyle={styles.list}>
              {rows.map(memo => (
                <TouchableOpacity
                  key={memo.id}
                  onPress={() => {
                    onMemoNavigate?.(memo.id)
                    onClose()
                  }}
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
            </ScrollView>
          )}
        </View>
      </View>
    </Modal>
  )
}

const styles = StyleSheet.create({
  overlay: {
    flex: 1,
    justifyContent: 'flex-end',
    backgroundColor: 'rgba(0,0,0,0.35)',
  },
  sheet: {
    maxHeight: '75%',
    borderTopLeftRadius: 16,
    borderTopRightRadius: 16,
    paddingHorizontal: 16,
    paddingTop: 16,
  },
  header: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 8,
  },
  title: { fontSize: 16, fontWeight: '700', flex: 1 },
  count: { fontSize: 12 },
  list: { paddingBottom: 8 },
  row: { paddingVertical: 10 },
  excerpt: { fontSize: 14, lineHeight: 20 },
  date: { fontSize: 11, marginTop: 4 },
  empty: { alignItems: 'center', justifyContent: 'center', paddingVertical: 36, gap: 8 },
  emptyText: { fontSize: 13 },
})
