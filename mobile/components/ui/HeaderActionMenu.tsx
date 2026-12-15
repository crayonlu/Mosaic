import { MenuView, type MenuAction } from '@expo/ui/community/menu'
import type { ReactNode } from 'react'
import { StyleSheet, View } from 'react-native'

export interface HeaderMenuItem {
  label: string
  icon?: ReactNode
  destructive?: boolean
  onPress: () => void
}

interface HeaderActionMenuProps {
  trigger: ReactNode
  items: HeaderMenuItem[]
  accessibilityLabel?: string
}

/**
 * Header dropdown menu backed by the Expo UI community MenuView (SwiftUI Menu on
 * iOS, Material 3 DropdownMenu on Android).
 *
 * `icon` is accepted for API compatibility but not forwarded: the native menu
 * action image accepts an SF Symbol name or image source, not an arbitrary
 * React element.
 */
export function HeaderActionMenu({ trigger, items, accessibilityLabel }: HeaderActionMenuProps) {
  const actions: MenuAction[] = items.map((item, index) => ({
    id: String(index),
    title: item.label,
    attributes: item.destructive ? { destructive: true } : undefined,
  }))

  return (
    <MenuView
      actions={actions}
      onPressAction={event => {
        const item = items[Number(event.nativeEvent.event)]
        item?.onPress()
      }}
    >
      <View style={styles.trigger} accessible accessibilityLabel={accessibilityLabel}>
        {trigger}
      </View>
    </MenuView>
  )
}

const styles = StyleSheet.create({
  trigger: {
    padding: 4,
  },
})
