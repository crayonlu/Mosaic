import { useThemeStore } from '@/stores/themeStore'
import { Search, X } from 'lucide-react-native'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { StyleSheet, TextInput, TouchableOpacity, View } from 'react-native'

interface SearchInputProps {
  value: string
  onChangeText: (text: string) => void
  placeholder?: string
  onSubmit?: () => void
  style?: object
  testID?: string
}

export function SearchInput({
  value,
  onChangeText,
  placeholder,
  onSubmit,
  style,
  testID,
}: SearchInputProps) {
  const { t } = useTranslation()
  const { theme } = useThemeStore()
  const [isFocused, setIsFocused] = useState(false)

  const resolvedPlaceholder = placeholder || t('search.placeholder')

  const handleClear = () => {
    onChangeText('')
  }

  return (
    <View
      style={[
        styles.container,
        style,
        {
          backgroundColor: theme.surfaceMuted,
          borderColor: isFocused ? theme.border : 'transparent',
          borderWidth: isFocused ? StyleSheet.hairlineWidth : 0,
        },
      ]}
    >
      <Search size={20} color={theme.textSecondary} />
      <TextInput
        testID={testID}
        style={[styles.input, { color: theme.text }]}
        value={value}
        onChangeText={onChangeText}
        placeholder={resolvedPlaceholder}
        placeholderTextColor={theme.textSecondary}
        onSubmitEditing={onSubmit}
        onFocus={() => setIsFocused(true)}
        onBlur={() => setIsFocused(false)}
        returnKeyType="search"
        autoCapitalize="none"
      />
      {value.length > 0 && (
        <TouchableOpacity onPress={handleClear} style={styles.clearButton}>
          <X size={18} color={theme.textSecondary} />
        </TouchableOpacity>
      )}
    </View>
  )
}

const styles = StyleSheet.create({
  container: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: 12,
    paddingVertical: 10,
    borderRadius: 12,
    gap: 8,
  },
  input: {
    flex: 1,
    fontSize: 16,
    paddingVertical: 0,
  },
  clearButton: {
    padding: 4,
  },
})
