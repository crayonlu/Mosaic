import { describe, expect, test } from 'bun:test'
import { countUniqueReferences } from './memoReferenceUtils.ts'

const item = id => ({ id, excerpt: '', score: 0, reason: '', createdAt: 0 })

describe('countUniqueReferences', () => {
  test('deduplicates the same memo across bots', () => {
    expect(
      countUniqueReferences({
        a: { retrievedMemos: [item('m1'), item('m2')] },
        b: { retrievedMemos: [item('m2'), item('m3')] },
      })
    ).toBe(3)
  })

  test('returns zero for missing contexts', () => {
    expect(countUniqueReferences(undefined)).toBe(0)
    expect(countUniqueReferences({})).toBe(0)
  })
})
