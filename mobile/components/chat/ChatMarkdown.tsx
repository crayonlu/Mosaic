import { buildEnrichedMarkdownStyle } from '@/lib/markdown/enrichedMarkdownStyle'
import { useThemeStore } from '@/stores/themeStore'
import { memo, useMemo } from 'react'
import { EnrichedMarkdownText } from 'react-native-enriched-markdown'

interface ChatMarkdownProps {
  markdown: string
  /** Animates text as it arrives. */
  streaming?: boolean
}

/** GitHub-flavoured markdown in the theme's text and code colours. */
export const ChatMarkdown = memo(function ChatMarkdown({
  markdown,
  streaming = false,
}: ChatMarkdownProps) {
  const { theme } = useThemeStore()
  const markdownStyle = useMemo(() => buildEnrichedMarkdownStyle(theme), [theme])
  return (
    <EnrichedMarkdownText
      markdown={markdown}
      flavor="github"
      markdownStyle={markdownStyle}
      streamingAnimation={streaming}
    />
  )
})
