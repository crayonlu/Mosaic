import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

const ROOT = import.meta.dir
const read = path => readFileSync(join(ROOT, path), 'utf8')

describe('Maestro E2E scaffolding audit', () => {
  test('mobile/.maestro workspace and smoke flows exist', () => {
    const config = read('.maestro/config.yaml')
    expect(config).toContain('flows:')
    expect(config).toContain('flows/*.yaml')

    const app = JSON.parse(read('app.json')).expo
    const appId = app.ios.bundleIdentifier

    for (const flow of [
      '.maestro/flows/01-onboarding.yaml',
      '.maestro/flows/02-setup-validation.yaml',
      '.maestro/flows/03-theme-picker-selection.yaml',
    ]) {
      const text = read(flow)
      expect(text).toContain(`appId: ${appId}`)
      expect(text).toContain('launchApp')
      expect(text).toContain('assertVisible')
    }
    expect(app.android.package).toBe(appId)
  })

  test('every id referenced by a Maestro flow exists in the app source', () => {
    const source = [
      read('app/setup.tsx'),
      read('app/theme-picker.tsx'),
      read('app/(tabs)/index.tsx'),
      read('app/(tabs)/search.tsx'),
      read('app/(tabs)/settings.tsx'),
      read('app/(tabs)/archive.tsx'),
      read('app/(tabs)/_layout.tsx'),
      read('components/search/SearchInput.tsx'),
      read('components/editor/MemoInput.tsx'),
    ].join('\n')

    const known = new Set()
    for (const match of source.matchAll(/testID="([^"]+)"/g)) known.add(match[1])
    for (const match of source.matchAll(/tabBarButtonTestID: '([^']+)'/g)) known.add(match[1])
    // theme-option ids come from the `theme-option-${name}` template
    known.add('theme-option-quietPaper')
    known.add('theme-option-cleanSlate')

    const flows = [
      '.maestro/flows/01-onboarding.yaml',
      '.maestro/flows/02-setup-validation.yaml',
      '.maestro/flows/03-theme-picker-selection.yaml',
      '.maestro/optional/auth-smoke.yaml',
    ]
    for (const flow of flows) {
      for (const match of read(flow).matchAll(/id:\s*'([^']+)'/g)) {
        expect(known.has(match[1])).toBe(true)
      }
    }
  })

  test('e2e build profile, EAS workflows and npm scripts are wired', () => {
    const eas = JSON.parse(read('eas.json'))
    expect(eas.build['e2e-test']).toBeDefined()
    expect(eas.build['e2e-test'].ios.simulator).toBe(true)
    expect(eas.build['e2e-test'].android.buildType).toBe('apk')

    for (const workflow of [
      '.eas/workflows/e2e-test-android.yml',
      '.eas/workflows/e2e-test-ios.yml',
    ]) {
      const text = read(workflow)
      expect(text).toContain('type: maestro')
      expect(text).toContain('profile: e2e-test')
      expect(text).toContain('.maestro/flows/01-onboarding.yaml')
    }

    const pkg = JSON.parse(read('package.json'))
    expect(pkg.scripts.e2e).toContain('maestro test')
    expect(pkg.scripts['e2e:smoke']).toContain('--include-tags smoke')
  })
})
