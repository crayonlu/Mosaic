import { useThemeStore } from '@/stores/themeStore'
import { FileText, X } from 'lucide-react-native'
import dayjs from 'dayjs'
import { useMemo, useState, useEffect } from 'react'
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
  botNames: Record<string, string>
  onClose: () => void
  onMemoNavigate?: (memoId: string) => void
}

export function MemoReferenceSheet({
  visible,
  contexts,
  isLoading,
  botNames,
  onClose,
  onMemoNavigate,
}: MemoReferenceSheetProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const insets = useSafeAreaInsets()
  const [selectedBot, setSelectedBot] = useState('all')

  useEffect(() => {
    if (visible) setSelectedBot('all')
  }, [visible])

  const groups = useMemo(
    () =>
      Object.entries(contexts ?? {}).map(([botId, context]) => ({
        botId,
        botName: botNames[botId] ?? botId,
        memos: context.retrievedMemos,
      })),
    [botNames, contexts]
  )
  const activeGroups = groups.filter(group => group.memos.length > 0)
  const filteredGroups =
    selectedBot === 'all' ? activeGroups : activeGroups.filter(group => group.botId === selectedBot)

  const rows = useMemo(() => {
    const merged = new Map<string, { memo: RetrievedMemoItem; botIds: Set<string> }>()
    for (const group of filteredGroups) {
      for (const memo of group.memos) {
        const existing = merged.get(memo.id)
        if (existing) {
          existing.botIds.add(group.botId)
        } else {
          merged.set(memo.id, { memo, botIds: new Set([group.botId]) })
        }
      }
    }
    return Array.from(merged.values()).sort(
      (a, b) => b.memo.score - a.memo.score || b.memo.createdAt - a.memo.createdAt
    )
  }, [filteredGroups])

  return (
    <Modal visible={visible} transparent animationType="slide" onRequestClose={onClose}>
      <View style={styles.overlay}>
        <Pressable style={StyleSheet.absoluteFill} onPress={onClose} />
        <View
          style={[
            styles.sheet,
            {
              backgroundColor: theme.background,
              paddingBottom: insets.bottom + 16,
            },
          ]}
        >
          <View style={styles.header}>
            <View style={{ flex: 1 }}>
              <Text style={[styles.title, { color: theme.text }]}>
                {t('botReply.referenceTitle')}
              </Text>
              <Text style={[styles.subtitle, { color: theme.textSecondary }]}>
                {t('botReply.referenceSubtitle')}
              </Text>
            </View>
            <TouchableOpacity onPress={onClose} hitSlop={8} accessibilityRole="button">
              <X size={18} color={theme.textSecondary} />
            </TouchableOpacity>
          </View>

          {activeGroups.length > 1 ? (
            <ScrollView
              horizontal
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.chips}
            >
              <TouchableOpacity
                onPress={() => setSelectedBot('all')}
                style={[
                  styles.chip,
                  {
                    backgroundColor: selectedBot === 'all' ? theme.surfaceMuted : 'transparent',
                    borderColor: theme.border,
                  },
                ]}
              >
                <Text style={{ color: theme.text, fontSize: 12 }}>
                  {t('botReply.referenceAll')}
                </Text>
              </TouchableOpacity>
              {activeGroups.map(group => (
                <TouchableOpacity
                  key={group.botId}
                  onPress={() => setSelectedBot(group.botId)}
                  style={[
                    styles.chip,
                    {
                      backgroundColor:
                        selectedBot === group.botId ? theme.surfaceMuted : 'transparent',
                      borderColor: theme.border,
                    },
                  ]}
                >
                  <Text style={{ color: theme.text, fontSize: 12 }}>{group.botName}</Text>
                </TouchableOpacity>
              ))}
            </ScrollView>
          ) : null}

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
              {rows.map(({ memo, botIds }) => (
                <TouchableOpacity
                  key={memo.id}
                  onPress={() => {
                    onMemoNavigate?.(memo.id)
                    onClose()
                  }}
                  activeOpacity={0.7}
                  style={[styles.row, { borderBottomColor: theme.border }]}
                >
                  <View style={styles.rowBody}>
                    <Text style={[styles.excerpt, { color: theme.text }]} numberOfLines={2}>
                      {memo.excerpt}
                    </Text>
                    <View style={styles.meta}>
                      <Text style={[styles.date, { color: theme.textTertiary }]}>
                        {dayjs(memo.createdAt).format(t('botReply.dateFormat'))}
                      </Text>
                      {selectedBot === 'all' ? (
                        <Text style={[styles.date, { color: theme.textTertiary }]}>
                          {t('botReply.referenceUsedBy', { count: botIds.size })}
                        </Text>
                      ) : null}
                    </View>
                  </View>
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
    alignItems: 'flex-start',
    gap: 12,
  },
  title: { fontSize: 16, fontWeight: '700' },
  subtitle: { fontSize: 12, lineHeight: 18, marginTop: 4 },
  chips: { gap: 8, paddingVertical: 12 },
  chip: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 14,
    paddingHorizontal: 10,
    paddingVertical: 5,
  },
  list: { paddingBottom: 8 },
  row: {
    paddingVertical: 10,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  rowBody: { flex: 1 },
  excerpt: { fontSize: 14, lineHeight: 20 },
  meta: { flexDirection: 'row', gap: 12, marginTop: 4 },
  date: { fontSize: 11 },
  empty: { alignItems: 'center', justifyContent: 'center', paddingVertical: 36, gap: 8 },
  emptyText: { fontSize: 13 },
})
