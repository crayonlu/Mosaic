import { toast } from '@/components/ui'
import { createSelectedMediaItems, type SelectedMediaItem } from '@/lib/media/upload'
import { useThemeStore } from '@/stores/themeStore'
import { Image } from 'expo-image'
import { ImagePlus, Send, Square, X } from 'lucide-react-native'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ActivityIndicator, Pressable, StyleSheet, TextInput, View } from 'react-native'

const MAX_IMAGES = 4

interface ChatComposerProps {
  /** A reply is being generated; the action button stops it. */
  busy: boolean
  uploading: boolean
  /** Resolves false when the message was not sent, so the draft comes back. */
  onSend: (text: string, media: SelectedMediaItem[]) => Promise<boolean>
  onStop: () => void
}

export function ChatComposer({ busy, uploading, onSend, onStop }: ChatComposerProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const [text, setText] = useState('')
  const [media, setMedia] = useState<SelectedMediaItem[]>([])

  const pickImages = useCallback(async () => {
    const slots = MAX_IMAGES - media.length
    if (slots <= 0) {
      toast.error(t('botThread.maxImages'))
      return
    }
    const { launchImageLibraryAsync } = await import('expo-image-picker')
    const result = await launchImageLibraryAsync({
      mediaTypes: ['images'],
      allowsMultipleSelection: true,
      selectionLimit: slots,
      quality: 0.8,
    })
    if (result.canceled) return
    const selected = (await createSelectedMediaItems(result.assets)).slice(0, slots)
    setMedia(prev => [...prev, ...selected])
  }, [media.length, t])

  const canSend = !busy && !uploading && (text.trim().length > 0 || media.length > 0)

  const send = useCallback(async () => {
    if (!canSend) return
    const draftText = text
    const draftMedia = media
    setText('')
    setMedia([])
    const sent = await onSend(draftText, draftMedia)
    if (!sent) {
      setText(draftText)
      setMedia(draftMedia)
    }
  }, [canSend, media, onSend, text])

  return (
    <View
      style={[styles.root, { borderTopColor: theme.border, backgroundColor: theme.background }]}
    >
      {media.length > 0 ? (
        <View style={styles.previews}>
          {media.map(item => (
            <View key={item.key} style={styles.preview}>
              <Image source={{ uri: item.uri }} style={styles.previewImage} contentFit="cover" />
              <Pressable
                onPress={() => setMedia(prev => prev.filter(entry => entry.key !== item.key))}
                hitSlop={8}
                accessibilityRole="button"
                accessibilityLabel={t('chat.removeImage')}
                style={[styles.remove, { backgroundColor: theme.text }]}
              >
                <X size={12} color={theme.background} />
              </Pressable>
            </View>
          ))}
        </View>
      ) : null}
      <View
        style={[
          styles.inputRow,
          { backgroundColor: theme.surface, borderRadius: theme.radius.medium },
        ]}
      >
        <Pressable
          testID="chat-pick-image"
          onPress={() => void pickImages()}
          disabled={uploading}
          hitSlop={6}
          accessibilityRole="button"
          accessibilityLabel={t('chat.pickImage')}
          style={styles.iconButton}
        >
          <ImagePlus size={20} color={theme.textSecondary} />
        </Pressable>
        <TextInput
          testID="chat-input"
          value={text}
          onChangeText={setText}
          placeholder={t('botThread.askPlaceholder')}
          placeholderTextColor={theme.textTertiary}
          multiline
          style={[styles.input, { color: theme.text }]}
        />
        {busy ? (
          <Pressable
            testID="chat-stop"
            onPress={onStop}
            hitSlop={6}
            accessibilityRole="button"
            accessibilityLabel={t('chat.stop')}
            style={[styles.action, { backgroundColor: theme.text }]}
          >
            <Square size={12} color={theme.background} fill={theme.background} />
          </Pressable>
        ) : (
          <Pressable
            testID="chat-send"
            onPress={() => void send()}
            disabled={!canSend}
            hitSlop={6}
            accessibilityRole="button"
            accessibilityLabel={t('chat.send')}
            style={[
              styles.action,
              { backgroundColor: canSend ? theme.primary : theme.surfaceMuted },
            ]}
          >
            {uploading ? (
              <ActivityIndicator size="small" color={theme.textTertiary} />
            ) : (
              <Send size={16} color={canSend ? theme.onPrimary : theme.textTertiary} />
            )}
          </Pressable>
        )}
      </View>
    </View>
  )
}

const styles = StyleSheet.create({
  root: {
    borderTopWidth: StyleSheet.hairlineWidth,
    paddingHorizontal: 12,
    paddingVertical: 8,
    gap: 8,
  },
  previews: {
    flexDirection: 'row',
    gap: 8,
  },
  preview: {
    width: 56,
    height: 56,
  },
  previewImage: {
    width: 56,
    height: 56,
    borderRadius: 8,
  },
  remove: {
    position: 'absolute',
    top: -6,
    right: -6,
    width: 20,
    height: 20,
    borderRadius: 10,
    alignItems: 'center',
    justifyContent: 'center',
  },
  inputRow: {
    flexDirection: 'row',
    alignItems: 'flex-end',
    paddingHorizontal: 6,
    paddingVertical: 6,
    gap: 4,
  },
  iconButton: {
    width: 36,
    height: 36,
    alignItems: 'center',
    justifyContent: 'center',
  },
  input: {
    flex: 1,
    maxHeight: 120,
    minHeight: 36,
    fontSize: 16,
    paddingHorizontal: 4,
    paddingVertical: 8,
  },
  action: {
    width: 36,
    height: 36,
    borderRadius: 18,
    alignItems: 'center',
    justifyContent: 'center',
  },
})
