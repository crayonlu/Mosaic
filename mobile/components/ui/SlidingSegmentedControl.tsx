import { SegmentedControl } from '@expo/ui/community/segmented-control'

export interface SegmentOption {
  label: string
  value: string
}

interface SlidingSegmentedControlProps {
  options: SegmentOption[]
  value: string
  onChange: (value: string) => void
  /** Kept for API compatibility — the native control owns its styling. */
  surfaceMuted: string
  surface: string
  textColor: string
  textMuted: string
  radius: number
}

/**
 * Thin wrapper over the Expo UI community SegmentedControl (SwiftUI / Jetpack
 * Compose). Replaces the previous Reanimated-driven sliding thumb implementation.
 */
export function SlidingSegmentedControl({
  options,
  value,
  onChange,
  textColor,
}: SlidingSegmentedControlProps) {
  const selectedIndex = Math.max(
    0,
    options.findIndex(option => option.value === value)
  )

  return (
    <SegmentedControl
      values={options.map(option => option.label)}
      selectedIndex={selectedIndex}
      onValueChange={label => {
        const match = options.find(option => option.label === label)
        if (match) onChange(match.value)
      }}
      tintColor={textColor}
      style={{ width: '100%' }}
    />
  )
}
