import { useTheme } from '@/hooks/useTheme'
import { Button as ExpoButton, Host, Row, Text as ExpoText } from '@expo/ui'
import type { JSX } from 'react'
import { ActivityIndicator, Pressable, StyleProp, StyleSheet, View, ViewStyle } from 'react-native'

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

  return (
    <Pressable
      testID={testID}
      accessible
      accessibilityRole="button"
      accessibilityLabel={title}
      onPress={onPress}
      disabled={isInactive}
      style={style}
    >
      <View
        style={[
          styles.button,
          {
            backgroundColor: getBackgroundColor(),
            paddingVertical: getPaddingVertical(),
            paddingHorizontal: getPaddingHorizontal(),
            width: fullWidth ? '100%' : undefined,
            borderRadius: theme.radius.medium,
            opacity: isInactive ? theme.state.disabledOpacity : 1,
          },
        ]}
      >
        <Host matchContents pointerEvents="none" seedColor={theme.primary}>
          <ExpoButton
            variant="text"
            disabled={isInactive}
            style={{ backgroundColor: 'transparent', paddingVertical: 0, paddingHorizontal: 0 }}
          >
            {loading ? (
              <ActivityIndicator color={getTextColor()} size="small" />
            ) : (
              <Row spacing={8} alignment="center">
                {leftIcon}
                {title ? (
                  <ExpoText
                    numberOfLines={1}
                    textStyle={{
                      color: getTextColor(),
                      fontSize: getFontSize(),
                      fontWeight: '500',
                      textAlign: 'center',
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
    </Pressable>
  )
}

const styles = StyleSheet.create({
  button: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'center',
    minHeight: 40,
  },
})
