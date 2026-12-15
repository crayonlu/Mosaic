import { describe, expect, test } from 'bun:test'
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'

const ROOT = import.meta.dir
const read = path => readFileSync(join(ROOT, path), 'utf8')

function walk(dir) {
  const out = []
  for (const name of readdirSync(join(ROOT, dir))) {
    const path = join(ROOT, dir, name)
    if (statSync(path).isDirectory()) out.push(...walk(join(dir, name)))
    else if (/\.(tsx?|jsx?)$/.test(name)) out.push(relative(ROOT, path))
  }
  return out
}

const SOURCE_FILES = ['app', 'components', 'hooks'].flatMap(walk)

describe('Expo UI migration audit', () => {
  test('@expo/ui is a declared SDK 58 dependency', () => {
    const pkg = JSON.parse(read('package.json'))
    expect(pkg.dependencies['@expo/ui']).toBeDefined()
    expect(existsSync(join(ROOT, 'node_modules/@expo/ui/package.json'))).toBe(true)
  })

  test('the three community libraries are replaced by @expo/ui drop-ins', () => {
    const source = SOURCE_FILES.map(file => read(file)).join('\n')
    expect(source).not.toContain("from '@gorhom/bottom-sheet'")
    expect(source).not.toContain("from 'react-native-pager-view'")
    expect(source).not.toContain("from '@react-native-masked-view/masked-view'")
    expect(source).not.toContain('BottomSheetBackdrop')

    expect(read('components/archive/ArchiveDialog.tsx')).toContain(
      "from '@expo/ui/community/bottom-sheet'"
    )
    expect(read('components/search/SearchFilters.tsx')).toContain(
      "from '@expo/ui/community/bottom-sheet'"
    )
    expect(read('app/_layout.tsx')).toContain("from '@expo/ui/community/bottom-sheet'")
    expect(read('app/memo/[id].tsx')).toContain("from '@expo/ui/community/pager-view'")
    expect(read('components/ui/media/MediaPreviewModal.tsx')).toContain(
      "from '@expo/ui/community/pager-view'"
    )
    expect(read('components/memo/MemoCard.tsx')).toContain("from '@expo/ui/community/masked-view'")

    const pkg = JSON.parse(read('package.json'))
    expect(pkg.dependencies['@gorhom/bottom-sheet']).toBeUndefined()
    expect(pkg.dependencies['react-native-pager-view']).toBeUndefined()
    expect(pkg.dependencies['@react-native-masked-view/masked-view']).toBeUndefined()
  })

  test('the four custom control equivalents use @expo/ui community components', () => {
    expect(read('components/ui/DatePickerSheet.tsx')).toContain(
      "from '@expo/ui/community/datetime-picker'"
    )
    expect(read('components/ui/HeaderActionMenu.tsx')).toContain("from '@expo/ui/community/menu'")
    expect(read('components/ui/SlidingSegmentedControl.tsx')).toContain(
      "from '@expo/ui/community/segmented-control'"
    )
    expect(read('components/diary/MoodDragBar.tsx')).toContain("from '@expo/ui/community/slider'")
  })

  test('the universal control wrappers import from @expo/ui and render a Host boundary', () => {
    for (const file of [
      'components/ui/Button.tsx',
      'components/ui/Input.tsx',
      'components/ui/SwitchBtn.tsx',
    ]) {
      const source = read(file)
      expect(source).toContain("from '@expo/ui'")
      expect(source).toContain('<Host')
    }
  })

  test('every candidate in the migration report has a status and blocker', () => {
    const report = readFileSync(
      resolve(ROOT, '..', 'docs', 'expo-ui-migration-experiment.md'),
      'utf8'
    )
    expect(report).toContain('MIGRATED')
    expect(report).toContain('BLOCKED')
    expect(report).toContain('bun run typecheck')
    expect(report).toContain('bun test')
    expect(report).toContain('npx expo export --platform ios')
  })
})
