import { describe, expect, test } from 'bun:test'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const dir = dirname(fileURLToPath(import.meta.url))
const database = readFileSync(join(dir, 'database.ts'), 'utf8')
const repositories = readFileSync(join(dir, 'repositories.ts'), 'utf8')

describe('offline memo schema', () => {
  test('memos table persists ai_summary and revision_count', () => {
    expect(database).toContain('ai_summary     TEXT')
    expect(database).toContain('revision_count INTEGER NOT NULL DEFAULT 1')
  })

  test('existing installs migrate to user_version 2', () => {
    expect(database).toContain('ALTER TABLE memos ADD COLUMN ai_summary TEXT')
    expect(database).toContain(
      'ALTER TABLE memos ADD COLUMN revision_count INTEGER NOT NULL DEFAULT 1'
    )
    expect(database).toContain('PRAGMA user_version = 2')
  })

  test('memo writes and reads include ai_summary and revision_count', () => {
    expect(repositories).toContain('ai_summary')
    expect(repositories).toContain('revision_count')
    expect(repositories).toContain('aiSummary: row.ai_summary')
    expect(repositories).toContain('revisionCount: row.revision_count')
    expect(repositories.match(/ai_summary/g)?.length ?? 0).toBeGreaterThanOrEqual(3)
  })
})
