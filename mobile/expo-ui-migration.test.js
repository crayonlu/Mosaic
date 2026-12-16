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

const SOURCE_FILES = ['app', 'components', 'hooks', 'lib']
  .flatMap(walk)
  .filter(file => !/\.test\.[jt]sx?$/.test(file))
const IOS_ONLY = /\.ios\.tsx?$/

// Expo UI ships on iOS only. Android keeps the pre-migration React Native implementations,
// selected by Metro's platform extensions: `X.ios.tsx` for iOS, `X.tsx` for Android.
const SPLIT_CONTROLS = [
  'components/ui/Button',
  'components/ui/Input',
  'components/ui/SwitchBtn',
  'components/ui/DatePickerSheet',
  'components/ui/SlidingSegmentedControl',
  'components/diary/MoodDragBar',
  'components/archive/ArchiveDialog',
  'components/search/SearchFilters',
]

describe('Expo UI migration audit (iOS only)', () => {
  test('@expo/ui and the Android community libraries are declared dependencies', () => {
    const pkg = JSON.parse(read('package.json'))
    expect(pkg.dependencies['@expo/ui']).toBeDefined()
    expect(existsSync(join(ROOT, 'node_modules/@expo/ui/package.json'))).toBe(true)
    expect(pkg.dependencies['@gorhom/bottom-sheet']).toBeDefined()
    expect(pkg.dependencies['react-native-pager-view']).toBeDefined()
    expect(pkg.dependencies['@react-native-masked-view/masked-view']).toBeDefined()
  })

  test('@expo/ui is only imported from iOS platform files', () => {
    const offenders = SOURCE_FILES.filter(
      file => !IOS_ONLY.test(file) && read(file).includes("from '@expo/ui")
    )
    expect(offenders).toEqual([])
  })

  test('every split control has an iOS Expo UI file and an Android React Native file', () => {
    for (const base of SPLIT_CONTROLS) {
      expect(existsSync(join(ROOT, `${base}.ios.tsx`))).toBe(true)
      expect(read(`${base}.ios.tsx`)).toContain("from '@expo/ui")
      expect(read(`${base}.tsx`)).not.toContain('@expo/ui')
    }
  })

  test('bottom sheets use Expo UI on iOS and @gorhom/bottom-sheet on Android', () => {
    for (const file of ['components/archive/ArchiveDialog', 'components/search/SearchFilters']) {
      expect(read(`${file}.ios.tsx`)).toContain("from '@expo/ui/community/bottom-sheet'")
      expect(read(`${file}.tsx`)).toContain("from '@gorhom/bottom-sheet'")
    }
    expect(read('app/_layout.tsx')).toContain("from '@/lib/native/bottom-sheet'")
  })

  test('pager and masked views go through platform wrappers', () => {
    expect(read('lib/native/pager-view.ios.ts')).toContain('@expo/ui/community/pager-view')
    expect(read('lib/native/pager-view.ts')).toContain("from 'react-native-pager-view'")
    expect(read('lib/native/masked-view.ios.ts')).toContain('@expo/ui/community/masked-view')
    expect(read('lib/native/masked-view.ts')).toContain('@react-native-masked-view/masked-view')
    expect(read('lib/native/bottom-sheet.ios.ts')).toContain('@expo/ui/community/bottom-sheet')
    expect(read('lib/native/bottom-sheet.ts')).toContain("from '@gorhom/bottom-sheet'")

    expect(read('app/memo/[id].tsx')).toContain("from '@/lib/native/pager-view'")
    expect(read('components/ui/media/MediaPreviewModal.tsx')).toContain(
      "from '@/lib/native/pager-view'"
    )
    expect(read('components/memo/MemoCard.tsx')).toContain("from '@/lib/native/masked-view'")
  })

  test('the iOS custom control equivalents use @expo/ui community components', () => {
    expect(read('components/ui/DatePickerSheet.ios.tsx')).toContain(
      "from '@expo/ui/community/datetime-picker'"
    )
    expect(read('components/ui/SlidingSegmentedControl.ios.tsx')).toContain(
      "from '@expo/ui/community/segmented-control'"
    )
    expect(read('components/diary/MoodDragBar.ios.tsx')).toContain(
      "from '@expo/ui/community/slider'"
    )
  })

  test('the iOS universal control wrappers import from @expo/ui and render a Host boundary', () => {
    for (const file of [
      'components/ui/Button.ios.tsx',
      'components/ui/Input.ios.tsx',
      'components/ui/SwitchBtn.ios.tsx',
    ]) {
      const source = read(file)
      expect(source).toContain("from '@expo/ui'")
      expect(source).toContain('<Host')
    }
  })

  test('Android Button and Input forward testID for E2E flows', () => {
    expect(read('components/ui/Button.tsx')).toContain('testID={testID}')
    expect(read('components/ui/Input.tsx')).toContain('extends TextInputProps')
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
