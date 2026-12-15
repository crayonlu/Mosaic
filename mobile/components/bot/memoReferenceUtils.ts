import type { MemoryContext } from '@mosaic/api'

export function countUniqueReferences(contexts?: Record<string, MemoryContext>): number {
  const ids = new Set<string>()
  for (const context of Object.values(contexts ?? {})) {
    for (const memo of context.retrievedMemos) ids.add(memo.id)
  }
  return ids.size
}
