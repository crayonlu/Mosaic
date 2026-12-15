import { useTheme } from '@/hooks/useTheme'
import { Button as ExpoButton, Host, Row, Text as ExpoText } from '@expo/ui'
import type { JSX } from 'react'
import { ActivityIndicator, StyleProp, StyleSheet, View, ViewStyle } from 'react-native'

export interface ButtonProps {
  title?: string
  onPress: () => void
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger'
  size?: 'small' | 'medium' | 'large'
  disabled?: boolean
  loading?: boolean
  fullWidth?: boolean
  style?: StyleProp<ViewStyle>
  leftIcon?: JSX.Element
  rightIcon?: JSX.Element
  testID?: string
}

export function Button({
  title,
  onPress,
  variant = 'primary',
  size = 'medium',
  disabled = false,
  loading = false,
  fullWidth = false,
  style,
  leftIcon,
  rightIcon,
  testID,
}: ButtonProps) {
  const { theme } = useTheme()
  const isInactive = disabled || loading

  const getBackgroundColor = () => {
    if (isInactive) {
      return variant === 'ghost' ? 'transparent' : theme.border
    }
    switch (variant) {
      case 'primary':
        return theme.primary
      case 'secondary':
        return theme.surfaceMuted
      case 'ghost':
        return 'transparent'
      case 'danger':
        return theme.error
      default:
        return theme.primary
    }
  }

  const getTextColor = () => {
    if (isInactive) {
      return theme.textSecondary
    }
    switch (variant) {
      case 'primary':
        return theme.onPrimary
      case 'secondary':
        return theme.text
      case 'ghost':
        return theme.primary
      case 'danger':
        return theme.onPrimary
      default:
        return theme.text
    }
  }

  const getPaddingVertical = () => {
    switch (size) {
      case 'small':
        return theme.spacingScale.small
      case 'medium':
        return theme.spacingScale.medium
      case 'large':
        return theme.spacingScale.large
      default:
        return theme.spacingScale.medium
    }
  }

  const getPaddingHorizontal = () => {
    switch (size) {
      case 'small':
        return leftIcon || rightIcon ? theme.spacingScale.medium : theme.spacingScale.large
      case 'medium':
        return leftIcon || rightIcon ? theme.spacingScale.large : theme.spacingScale.xlarge
      case 'large':
        return leftIcon || rightIcon ? theme.spacingScale.xlarge : theme.spacingScale.xxlarge
      default:
        return leftIcon || rightIcon ? theme.spacingScale.large : theme.spacingScale.xlarge
    }
  }

  const getFontSize = () => {
    switch (size) {
      case 'small':
        return theme.typography.caption.fontSize
      case 'medium':
        return theme.typography.body.fontSize
      case 'large':
        return theme.typography.bodyLarge.fontSize
      default:
        return theme.typography.body.fontSize
    }
  }

  const expoVariant =
    variant === 'primary' || variant === 'danger'
      ? 'filled'
      : variant === 'secondary'
        ? 'outlined'
        : 'text'

  return (
    <View
      testID={testID}
      accessible
      accessibilityRole="button"
      accessibilityLabel={title}
      style={[styles.host, fullWidth ? styles.fullWidth : null, style]}
    >
      <Host style={styles.hostContent} seedColor={theme.primary}>
        <ExpoButton
          variant={expoVariant}
          onPress={onPress}
          disabled={isInactive}
          testID={testID}
          style={{
            backgroundColor: getBackgroundColor(),
            borderRadius: theme.radius.medium,
            paddingVertical: getPaddingVertical(),
            paddingHorizontal: getPaddingHorizontal(),
            opacity: isInactive ? theme.state.disabledOpacity : 1,
            width: fullWidth ? '100%' : undefined,
          }}
        >
          {loading ? (
            <ActivityIndicator color={getTextColor()} size="small" />
          ) : (
            <Row spacing={8} alignment="center">
              {leftIcon}
              {title ? (
                <ExpoText
                  textStyle={{
                    color: getTextColor(),
                    fontSize: getFontSize(),
                    fontWeight: '500',
                  }}
                >
                  {title}
                </ExpoText>
              ) : null}
              {rightIcon}
            </Row>
          )}
        </ExpoButton>
      </Host>
    </View>
  )
}

const styles = StyleSheet.create({
  host: {
    alignSelf: 'flex-start',
  },
  hostContent: {
    alignSelf: 'stretch',
  },
  fullWidth: {
    alignSelf: 'stretch',
  },
})
