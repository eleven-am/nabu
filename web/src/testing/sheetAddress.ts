import { vi } from 'vitest'
import { sheetRoute, type SheetValue } from '@/ui/sheetRoute'

type Search = Record<string, SheetValue | undefined>

export function sheetAddressInMemory(initial: Search = {}) {
  let search = initial
  const navigate = vi.fn(async ({ search: next }: { search: (previous: Search) => Search }) => {
    search = next(search)
  })
  sheetRoute.attach({ navigate } as never)
  return { search: () => search, navigate }
}
