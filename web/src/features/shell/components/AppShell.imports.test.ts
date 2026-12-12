import { describe, expect, it } from 'vitest'
import source from './AppShell.tsx?raw'

const importedPaths = [...source.matchAll(/from\s+'([^']+)'/g)].map((match) => match[1])

describe('AppShell', () => {
  it.each(['@/features/transactions', '@/features/recurring', '@/features/payees'])('does not import from %s', (feature) => {
    expect(importedPaths.filter((path) => path?.startsWith(feature))).toEqual([])
  })
})
