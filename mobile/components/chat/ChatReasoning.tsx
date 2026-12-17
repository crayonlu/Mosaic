import { ExpandablePanel } from '@/components/ui/ExpandablePanel'
import { useThemeStore } from '@/stores/themeStore'
import { ChevronDown, ChevronUp, Lightbulb } from 'lucide-react-native'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from 'react-native'

interface ChatReasoningProps {
  content: string
  /** The model is still thinking: no answer text has arrived yet. */
  active: boolean
}

/** The model's reasoning, collapsed under a one-line label above the answer. */
export function ChatReasoning({ content, active }: ChatReasoningProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const [open, setOpen] = useState(false)

  return (
    <View style={styles.root}>
      <Pressable
        testID="chat-reasoning-toggle"
        onPress={() => setOpen(value => !value)}
        hitSlop={8}
        accessibilityRole="button"
        accessibilityLabel={t('chat.toggleReasoning')}
        accessibilityState={{ expanded: open }}
        style={styles.trigger}
      >
        {active ? (
          <ActivityIndicator size="small" color={theme.textTertiary} style={styles.spinner} />
        ) : (
          <Lightbulb size={13} color={theme.textTertiary} />
        )}
        <Text style={[styles.label, { color: theme.textTertiary }]}>
          {active ? t('chat.thinking') : t('chat.thought')}
        </Text>
        {open ? (
          <ChevronUp size={13} color={theme.textTertiary} />
        ) : (
          <ChevronDown size={13} color={theme.textTertiary} />
        )}
      </Pressable>
      <ExpandablePanel expanded={open} maxHeight={320}>
        <View style={[styles.body, { borderLeftColor: theme.border }]}>
          <Text selectable style={[styles.content, { color: theme.textSecondary }]}>
            {content}
          </Text>
        </View>
      </ExpandablePanel>
    </View>
  )
}

const styles = StyleSheet.create({
  root: {
    marginBottom: 6,
  },
  trigger: {
    alignSelf: 'flex-start',
    flexDirection: 'row',
    alignItems: 'center',
    gap: 4,
    paddingVertical: 2,
  },
  spinner: {
    transform: [{ scale: 0.7 }],
    width: 13,
    height: 13,
  },
  label: {
    fontSize: 13,
    lineHeight: 18,
  },
  body: {
    marginTop: 6,
    paddingLeft: 10,
    borderLeftWidth: 2,
  },
  content: {
    fontSize: 13,
    lineHeight: 20,
  },
})
