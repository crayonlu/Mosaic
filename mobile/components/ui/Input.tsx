import { useThemeStore } from '@/stores/themeStore'
import { Host, TextInput as ExpoTextInput, useNativeState } from '@expo/ui'
import type { TextInputProps as ExpoTextInputProps } from '@expo/ui'
import { Eye, EyeOff } from 'lucide-react-native'
import { useEffect, useState } from 'react'
import { StyleSheet, Text, TouchableOpacity, TextStyle, View } from 'react-native'

interface InputProps extends Pick<
  ExpoTextInputProps,
  | 'placeholder'
  | 'editable'
  | 'multiline'
  | 'numberOfLines'
  | 'secureTextEntry'
  | 'autoCapitalize'
  | 'autoCorrect'
  | 'keyboardType'
  | 'autoComplete'
  | 'autoFocus'
  | 'maxLength'
  | 'testID'
  | 'onSubmitEditing'
> {
  label?: string
  error?: string
  showPasswordToggle?: boolean
  value?: string
  onChangeText?: (text: string) => void
  style?: TextStyle
}

export function Input({
  label,
  error,
  showPasswordToggle,
  value,
  onChangeText,
  style,
  ...props
}: InputProps) {
  const { theme } = useThemeStore()
  const [passwordVisible, setPasswordVisible] = useState(false)
  const [isFocused, setIsFocused] = useState(false)

  // Expo UI's native TextInput is driven by an ObservableState instead of a
  // plain string. Keep it in sync with the controlled `value` prop.
  const text = useNativeState(value ?? '')

  useEffect(() => {
    if (text.get() !== (value ?? '')) {
      text.set(value ?? '')
    }
  }, [value, text])

  const borderColor = error ? theme.error : isFocused ? theme.primary : 'transparent'
  const borderWidth = error || isFocused ? 1 : 0
  const backgroundColor = isFocused ? theme.surface : theme.surfaceMuted

  return (
    <View style={styles.container}>
      {label && <Text style={[styles.label, { color: theme.text }]}>{label}</Text>}
      <View
        testID={props.testID}
        style={[
          styles.inputWrapper,
          {
            backgroundColor,
            borderColor,
            borderWidth,
            borderRadius: theme.radius.medium,
            paddingHorizontal: theme.spacing,
          },
        ]}
      >
        <Host style={styles.host}>
          <ExpoTextInput
            {...props}
            value={text}
            onChangeText={next => {
              text.set(next)
              onChangeText?.(next)
            }}
            onFocus={() => setIsFocused(true)}
            onBlur={() => setIsFocused(false)}
            secureTextEntry={showPasswordToggle ? !passwordVisible : props.secureTextEntry}
            placeholderTextColor={theme.textSecondary}
            textStyle={{
              color: style?.color ?? theme.text,
              fontSize: style?.fontSize ?? theme.typography.bodyLarge.fontSize,
            }}
            style={styles.input}
          />
        </Host>
        {showPasswordToggle && (
          <TouchableOpacity
            style={styles.toggleButton}
            onPress={() => setPasswordVisible(!passwordVisible)}
          >
            {passwordVisible ? (
              <EyeOff size={20} color={theme.textSecondary} />
            ) : (
              <Eye size={20} color={theme.textSecondary} />
            )}
          </TouchableOpacity>
        )}
      </View>
      {error && <Text style={[styles.error, { color: theme.error }]}>{error}</Text>}
    </View>
  )
}

const styles = StyleSheet.create({
  container: {
    flexDirection: 'column',
    width: '100%',
  },
  label: {
    fontSize: 14,
    fontWeight: '500',
    marginBottom: 8,
  },
  inputWrapper: {
    flexDirection: 'row',
    alignItems: 'center',
    width: '100%',
  },
  host: {
    flex: 1,
    minHeight: 48,
  },
  input: {
    height: 48,
  },
  toggleButton: {
    padding: 8,
    marginLeft: 4,
  },
  error: {
    fontSize: 12,
    marginTop: 4,
  },
})
