import { useTheme } from '@/hooks/useTheme'
import { Host, Switch } from '@expo/ui'
import { useCallback, useEffect, useState } from 'react'

export interface SwitchBtnProps {
  value: boolean
  onValueChange: (value: boolean) => void
  disabled?: boolean
}

export function SwitchBtn({ value, onValueChange, disabled }: SwitchBtnProps) {
  const { theme } = useTheme()
  const isDisabled = Boolean(disabled)
  const [localValue, setLocalValue] = useState(value)

  // Sync when parent value settles
  useEffect(() => {
    setLocalValue(value)
  }, [value])

  const handleChange = useCallback(
    (newValue: boolean) => {
      setLocalValue(newValue) // instant UI
      onValueChange(newValue) // notify parent (may be async)
    },
    [onValueChange]
  )

  return (
    <Host
      matchContents
      seedColor={theme.primary}
      style={{ opacity: isDisabled ? theme.state.disabledOpacity : 1 }}
    >
      <Switch value={localValue} onValueChange={handleChange} disabled={isDisabled} />
    </Host>
  )
}
