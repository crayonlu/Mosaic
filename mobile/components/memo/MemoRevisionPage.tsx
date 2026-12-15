import { BotReplyList } from '@/components/bot/BotReplyList'
import { MemoReferenceList } from '@/components/bot/MemoReferenceList'
import { countUniqueReferences } from '@/components/bot/memoReferenceUtils'
import { MarkdownRenderer } from '@/components/editor/MarkdownRenderer'
import { EditableAISummary } from '@/components/memo/EditableAISummary'
import { DraggableImageGrid } from '@/components/ui'
import { ExpandablePanel } from '@/components/ui/ExpandablePanel'
import type { MediaGridItem } from '@/components/ui/DraggableImageGrid'
import { useAuthHeaders } from '@/hooks/useAuthHeaders'
import { useMemoMemoryContexts } from '@/lib/query'
import { useTranslation } from 'react-i18next'
import { stringUtils } from '@/lib/utils/string'
import { useLocalResourceUriStore } from '@/stores/localResourceUriStore'
import { useThemeStore } from '@/stores/themeStore'
import type { BotReply, MemoRevision, MemoWithResources } from '@mosaic/api'
import { resourcesApi } from '@mosaic/api'
import { router } from 'expo-router'
import { BookOpen, ChevronDown, ChevronUp } from 'lucide-react-native'
import { useEffect, useMemo, useState } from 'react'
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native'
import Animated, { Easing, FadeIn } from 'react-native-reanimated'

interface MemoRevisionPageProps {
  memo: MemoWithResources
  revision: MemoRevision | null
  isLatest: boolean
  botReplies?: BotReply[]
  onBotReply: (reply: BotReply) => void
  onSaveAISummary?: (text: string) => Promise<void>
  onTagPress?: (tag: string) => void
}

export function MemoRevisionPage({
  memo,
  revision,
  isLatest,
  botReplies,
  onBotReply,
  onSaveAISummary,
  onTagPress,
}: MemoRevisionPageProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const { headers: authHeaders } = useAuthHeaders()
  const localUriByResourceId = useLocalResourceUriStore(state => state.localUriByResourceId)

  const content = isLatest ? memo.content : (revision?.content ?? '')
  const tags = isLatest ? memo.tags : (revision?.tags ?? [])
  const aiSummary = isLatest ? memo.aiSummary : revision?.aiSummary
  const timestamp = isLatest ? memo.updatedAt : (revision?.createdAt ?? memo.createdAt)
  const isFirstRevision = revision?.revisionNumber === 1

  const timeLabel = isFirstRevision
    ? t('memoRevision.createdAt', { time: stringUtils.formatDateTime(timestamp) })
    : t('memoRevision.updatedAt', { time: stringUtils.formatDateTime(timestamp) })

  const [referenceOpen, setReferenceOpen] = useState(false)
  const { data: memoContexts, isLoading: contextsLoading } = useMemoMemoryContexts(memo.id, {
    enabled: isLatest,
  })
  const referenceCount = countUniqueReferences(memoContexts?.contexts)
  useEffect(() => {
    setReferenceOpen(false)
  }, [memo.id])

  const mediaItems: MediaGridItem[] = useMemo(
    () =>
      (memo.resources ?? []).map(r => ({
        key: r.id,
        uri: resourcesApi.getDownloadUrl(r.id),
        type: r.resourceType,
        thumbnailUri: r.resourceType === 'video' ? resourcesApi.getThumbnailUrl(r.id) : undefined,
        localUri: localUriByResourceId[r.id],
        width: r.metadata?.width,
        height: r.metadata?.height,
      })),
    [memo.resources, localUriByResourceId]
  )

  return (
    <ScrollView
      style={styles.scroll}
      contentContainerStyle={styles.contentContainer}
      scrollEnabled
      nestedScrollEnabled
      showsVerticalScrollIndicator
      alwaysBounceVertical
      keyboardShouldPersistTaps="handled"
    >
      <View style={styles.revisionBar}>
        <Text style={[styles.revisionTime, { color: theme.textSecondary }]}>{timeLabel}</Text>
        {!isLatest && revision && (
          <View style={[styles.revisionBadge, { backgroundColor: theme.surfaceMuted }]}>
            <Text style={[styles.revisionBadgeText, { color: theme.textSecondary }]}>
              {t('memoRevision.revisionNumber', { n: revision.revisionNumber })}
            </Text>
          </View>
        )}
      </View>

      {aiSummary && isLatest && onSaveAISummary ? (
        <EditableAISummary summary={aiSummary} onSave={onSaveAISummary} />
      ) : aiSummary ? (
        <Animated.View
          entering={FadeIn.duration(200).easing(Easing.out(Easing.cubic))}
          style={[
            styles.aiSummaryContainer,
            {
              backgroundColor: theme.surfaceMuted,
              borderRadius: theme.radius.medium,
            },
          ]}
        >
          <Text style={[styles.aiSummaryTitle, { color: theme.text }]}>
            {t('memoRevision.aiSummary')}
          </Text>
          <MarkdownRenderer content={aiSummary} />
        </Animated.View>
      ) : null}

      <View style={styles.contentPad}>
        <MarkdownRenderer content={content} />
      </View>

      {mediaItems.length > 0 && (
        <View style={styles.resourcesContainer}>
          <DraggableImageGrid items={mediaItems} authHeaders={authHeaders} draggable={false} />
        </View>
      )}

      <View style={styles.tagsContainer}>
        {tags.length > 0 ? (
          tags.map(tag => (
            <Pressable
              key={tag}
              onPress={onTagPress ? () => onTagPress(tag) : undefined}
              disabled={!onTagPress}
              hitSlop={6}
              style={({ pressed }) => [
                styles.tag,
                { backgroundColor: theme.surfaceMuted },
                pressed && onTagPress ? styles.tagPressed : null,
              ]}
              accessibilityRole={onTagPress ? 'button' : undefined}
              accessibilityLabel={
                onTagPress ? t('memoRevision.tagFilterLabel', { tag }) : undefined
              }
            >
              <Text style={[styles.tagText, { color: theme.textSecondary }]}>#{tag}</Text>
            </Pressable>
          ))
        ) : (
          <Text style={[styles.tagText, { color: theme.textTertiary }]}>
            {t('memoRevision.noTags')}
          </Text>
        )}
      </View>

      {isLatest && botReplies && (
        <>
          {referenceCount > 0 ? (
            <>
              <Pressable
                onPress={() => setReferenceOpen(value => !value)}
                style={styles.referenceEntry}
                accessibilityRole="button"
                accessibilityLabel={t('botReply.referenceOpen', { count: referenceCount })}
              >
                <BookOpen size={14} color={theme.textSecondary} />
                <Text style={[styles.referenceEntryText, { color: theme.textSecondary }]}>
                  {t('botReply.referenceTitle')} ·{' '}
                  {t('botReply.referenceCount', { count: referenceCount })}
                </Text>
                {referenceOpen ? (
                  <ChevronUp size={14} color={theme.textTertiary} />
                ) : (
                  <ChevronDown size={14} color={theme.textTertiary} />
                )}
              </Pressable>
              <ExpandablePanel expanded={referenceOpen} maxHeight={240}>
                <MemoReferenceList
                  contexts={memoContexts?.contexts}
                  isLoading={contextsLoading}
                  onMemoNavigate={id => router.push(`/memo/${id}`)}
                />
              </ExpandablePanel>
            </>
          ) : null}
          <BotReplyList
            replies={botReplies}
            revisionNumber={revision?.revisionNumber}
            onReply={onBotReply}
            onMemoNavigate={id => router.push(`/memo/${id}`)}
          />
        </>
      )}
    </ScrollView>
  )
}

const styles = StyleSheet.create({
  scroll: {
    flex: 1,
  },
  contentContainer: {
    flexGrow: 1,
    paddingTop: 8,
    paddingBottom: 20,
  },
  referenceEntry: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    paddingHorizontal: 16,
    paddingVertical: 8,
  },
  referenceEntryText: {
    fontSize: 12,
    lineHeight: 18,
    flex: 1,
  },
  aiSummaryContainer: {
    marginHorizontal: 16,
    marginTop: 8,
    padding: 12,
  },
  aiSummaryTitle: {
    fontSize: 12,
    fontWeight: '500',
    marginBottom: 4,
  },
  contentPad: {
    padding: 16,
  },
  resourcesContainer: {
    paddingHorizontal: 16,
    paddingVertical: 8,
  },
  tagsContainer: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    paddingHorizontal: 16,
    paddingBottom: 8,
    gap: 8,
  },
  tag: {
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: 999,
  },
  tagPressed: {
    opacity: 0.6,
  },
  tagText: {
    fontSize: 13,
  },
  revisionBar: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: 16,
    paddingTop: 10,
    paddingBottom: 2,
  },
  revisionTime: {
    fontSize: 12,
  },
  revisionBadge: {
    paddingHorizontal: 10,
    paddingVertical: 4,
    borderRadius: 999,
  },
  revisionBadgeText: {
    fontSize: 12,
  },
})
