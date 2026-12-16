import { useThemeStore } from '@/stores/themeStore'
import { DateTimePicker } from '@expo/ui/community/datetime-picker'
import dayjs from 'dayjs'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Modal, Pressable, StyleSheet, Text, TouchableOpacity, View } from 'react-native'
import { useSafeAreaInsets } from 'react-native-safe-area-context'

interface DatePickerSheetProps {
  visible: boolean
  selectedDate?: string
  onSelect: (date: string) => void
  onClose: () => void
  onClear?: () => void
  title?: string
  minDate?: string
  maxDate?: string
}

/**
 * Date picker sheet backed by the Expo UI community DateTimePicker
 * (SwiftUI DatePicker on iOS, Jetpack Compose DatePicker on Android).
 * Replaces the previous hand-built calendar grid.
 */
export function DatePickerSheet({
  visible,
  selectedDate,
  onSelect,
  onClose,
  onClear,
  title: titleProp,
  minDate,
  maxDate,
}: DatePickerSheetProps) {
  const { theme } = useThemeStore()
  const { t } = useTranslation()
  const insets = useSafeAreaInsets()

  const title = titleProp ?? t('datePicker.selectDate')
  const value = useMemo(
    () => (selectedDate ? dayjs(selectedDate).toDate() : new Date()),
    [selectedDate]
  )
  const minimumDate = useMemo(() => (minDate ? dayjs(minDate).toDate() : undefined), [minDate])
  const maximumDate = useMemo(() => (maxDate ? dayjs(maxDate).toDate() : undefined), [maxDate])

  if (!visible) return null

  const selectDate = (date: Date) => {
    onSelect(dayjs(date).format('YYYY-MM-DD'))
    onClose()
  }

  return (
    <Modal
      visible={visible}
      transparent
      animationType="fade"
      statusBarTranslucent
      onRequestClose={onClose}
    >
      <View style={styles.overlay}>
        <Pressable style={styles.backdrop} onPress={onClose} />

        <View
          style={[
            styles.sheet,
            { backgroundColor: theme.background, paddingBottom: Math.max(18, insets.bottom) },
          ]}
        >
          <Text style={[styles.title, { color: theme.text }]}>{title}</Text>

          <DateTimePicker
            value={value}
            mode="date"
            display="inline"
            presentation="inline"
            minimumDate={minimumDate}
            maximumDate={maximumDate}
            accentColor={theme.primary}
            onValueChange={(_event, date) => selectDate(date)}
          />

          <View style={styles.quickRow}>
            <TouchableOpacity
              style={[styles.quickButton, { backgroundColor: theme.surfaceMuted }]}
              onPress={() => selectDate(new Date())}
              activeOpacity={theme.state.pressedOpacity}
            >
              <Text style={[styles.quickButtonText, { color: theme.text }]}>
                {t('datePicker.today')}
              </Text>
            </TouchableOpacity>
            <TouchableOpacity
              style={[styles.quickButton, { backgroundColor: theme.surfaceMuted }]}
              onPress={() => {
                onClear?.()
                onClose()
              }}
              activeOpacity={theme.state.pressedOpacity}
            >
              <Text style={[styles.quickButtonText, { color: theme.textSecondary }]}>
                {t('common.clear')}
              </Text>
            </TouchableOpacity>
          </View>
        </View>
      </View>
    </Modal>
  )
}

const styles = StyleSheet.create({
  overlay: {
    flex: 1,
    justifyContent: 'flex-end',
  },
  backdrop: {
    ...StyleSheet.absoluteFill,
    backgroundColor: 'rgba(0, 0, 0, 0.24)',
  },
  sheet: {
    paddingHorizontal: 16,
    paddingTop: 12,
    paddingBottom: 18,
    borderTopLeftRadius: 20,
    borderTopRightRadius: 20,
  },
  title: {
    fontSize: 16,
    fontWeight: '500',
    marginBottom: 8,
  },
  quickRow: {
    flexDirection: 'row',
    gap: 8,
    marginTop: 8,
  },
  quickButton: {
    flex: 1,
    borderRadius: 12,
    paddingVertical: 10,
    alignItems: 'center',
    justifyContent: 'center',
  },
  quickButtonText: {
    fontSize: 14,
    fontWeight: '500',
  },
})
