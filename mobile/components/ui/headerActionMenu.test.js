import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'

const read = path => readFileSync(new URL(`../../${path}`, import.meta.url), 'utf8')

describe('HeaderActionMenu popover shadow', () => {
  test('renders an in-app menu surface so the shadow can be drawn on all four sides', () => {
    const source = read('components/ui/HeaderActionMenu.tsx')
    expect(source).not.toContain("from '@expo/ui/community/menu'")
    expect(source).toContain('Modal')
  })

  test('menu surface keeps the shadow unclipped and centered', () => {
    const source = read('components/ui/HeaderActionMenu.tsx')
    expect(source).not.toContain("overflow: 'hidden'")
    expect(source).toContain('shadowOffset: { width: 0, height: 0 }')
  })
})
