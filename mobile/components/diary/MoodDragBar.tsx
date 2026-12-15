import { MOOD_INTENSITY_LEVELS } from '@/constants/common'
import { useThemeStore } from '@/stores/themeStore'
import { Slider } from '@expo/ui/community/slider'

interface MoodDragBarProps {
  value: number
  onChange: (value: number) => void
  disabled?: boolean
  min?: number
  max?: number
}

/**
 * Thin wrapper over the Expo UI community Slider (SwiftUI / Jetpack Compose).
 * Replaces the previous Gesture Handler + Reanimated drag bar.
 */
export function MoodDragBar({
  value,
  onChange,
  disabled = false,
  min = 1,
  max = MOOD_INTENSITY_LEVELS,
}: MoodDragBarProps) {
  const { theme } = useThemeStore()

  return (
    <Slider
      value={value}
      minimumValue={min}
      maximumValue={max}
      step={1}
      disabled={disabled}
      onValueChange={next => onChange(Math.round(next))}
      minimumTrackTintColor={theme.primary}
      maximumTrackTintColor={theme.border}
      thumbTintColor={theme.primary}
      style={{ width: '100%', height: 24 }}
    />
  )
}
