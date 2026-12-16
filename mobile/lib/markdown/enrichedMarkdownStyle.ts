import type { Theme } from '@/constants/theme'
import type { MarkdownStyle } from 'react-native-enriched-markdown'

// The library defaults to a dark code block (#1F2937, GitHub-dark tokens). Use the
// theme's light code palette instead so code matches the rest of the app. Operator,
// punctuation and variable tokens are omitted and inherit `codeBlock.color`.
export function buildEnrichedMarkdownStyle(theme: Theme): MarkdownStyle {
  const { code } = theme
  return {
    codeBlock: {
      backgroundColor: code.background,
      borderColor: code.border,
      borderWidth: 1,
      borderRadius: theme.radius.small,
      padding: 12,
      color: code.text,
      fontSize: 13,
      lineHeight: 20,
      syntaxColors: { ...code.syntax },
    },
    code: {
      color: code.inlineText,
      backgroundColor: code.inlineBackground,
      borderColor: code.inlineBorder,
    },
  }
}
