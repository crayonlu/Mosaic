import { useThemeStore } from '@/stores/themeStore'
import { ChevronDown, ChevronUp, Lightbulb } from 'lucide-react-native'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ScrollView, StyleSheet, Text, TouchableOpacity, View } from 'react-native'

export function ThinkingDisclosure({ content }: { content?: string }) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const [open, setOpen] = useState(false)

  if (!content) return null

  return (
    <View style={styles.root}>
      <TouchableOpacity
        onPress={() => setOpen(value => !value)}
        activeOpacity={0.6}
        hitSlop={8}
        accessibilityRole="button"
        accessibilityLabel={t('botReply.toggleThinking')}
        style={styles.trigger}
      >
        <Lightbulb size={11} color={theme.textTertiary} />
        <Text style={[styles.label, { color: theme.textTertiary }]}>
          {t('botReply.thinkingTitle')}
        </Text>
        {open ? (
          <ChevronUp size={11} color={theme.textTertiary} />
        ) : (
          <ChevronDown size={11} color={theme.textTertiary} />
        )}
      </TouchableOpacity>
      {open ? (
        <ScrollView style={styles.expanded} showsVerticalScrollIndicator nestedScrollEnabled>
          <Text style={[styles.content, { color: theme.textSecondary }]}>{content}</Text>
        </ScrollView>
      ) : null}
    </View>
  )
}

const styles = StyleSheet.create({
  root: {
    marginTop: 2,
  },
  trigger: {
    alignSelf: 'flex-end',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 3,
    paddingVertical: 1,
  },
  label: {
    fontSize: 11,
    lineHeight: 16,
  },
  expanded: {
    maxHeight: 160,
    marginTop: 4,
    paddingLeft: 8,
    borderLeftWidth: 2,
    borderLeftColor: '#999',
  },
  content: {
    fontSize: 12,
    lineHeight: 18,
  },
})
