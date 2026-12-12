import { act, renderHook } from '@testing-library/react'
import { getSnapshot } from '@eleven-am/notifier'
import { describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, IsoDateTime, Tab, Uuid } from '@/lib/contract/types'
import { addToTabSheet } from '../state/addSheet'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { useTabViewModel } from './useTabViewModel'

const tabId = 'a1b2c3d4-0000-4000-8000-000000000001' as Uuid

const tab: Tab = {
  id: tabId,
  name: 'London & Paris',
  note: null,
  createdAt: '2026-12-01T10:00:00Z' as IsoDateTime,
  updatedAt: '2026-12-01T10:00:00Z' as IsoDateTime,
  first: '2026-11-28' as IsoDate,
  last: '2026-12-03' as IsoDate,
  count: 2,
  days: 6,
  totals: [{ currency: 'EUR', spent: '20' as DecimalString, received: '0' as DecimalString }],
}

const calls = vi.hoisted(() => ({ mutations: [] as [string, unknown][], navigate: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({ getRouteApi: () => ({ useParams: () => ({ tabId: 'a1b2c3d4-0000-4000-8000-000000000001' }) }), useNavigate: () => calls.navigate }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: () => ({ isPending: false, isError: false, error: null, data: tab, isPlaceholderData: false }),
  useNabuPages: () => ({ items: { isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }, hasMore: false, loadingMore: false, loadMore: vi.fn() }),
  useNabuMutation: (name: string) => ({
    isPending: false,
    mutateAsync: (variables: unknown) => {
      calls.mutations.push([name, variables])
      return Promise.resolve(true)
    },
  }),
}))

describe('useTabViewModel', () => {
  it('downloads the tab’s PDF in the viewer zone', () => {
    const { result } = renderHook(() => useTabViewModel())

    expect(result.current.documentUrl).toBe(`/v1/tabs/${tabId}.pdf?timezone=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone)}`)
    expect(result.current.detail).toMatchObject({ state: 'ready', tab: { name: 'London & Paris', days: 6, printable: true } })
  })

  it('renames with a trimmed name and clears an emptied note', async () => {
    const { result } = renderHook(() => useTabViewModel())

    act(() => result.current.startEditing())
    act(() => result.current.editDraft({ name: '  Londres  ', note: '   ' }))
    await act(() => result.current.saveDraft())

    expect(calls.mutations).toContainEqual(['updateTab', { id: tabId, name: 'Londres', note: null }])
    expect(result.current.draft).toBeNull()
  })

  it('opens the add sheet for this tab and goes back to every tab once deleted', async () => {
    const address = sheetAddressInMemory()
    const { result } = renderHook(() => useTabViewModel())

    act(() => result.current.addTransactions())
    expect(getSnapshot(addToTabSheet).tabId).toBe(tabId)
    expect(address.search()).toMatchObject({ tabSheet: tabId })

    await act(() => result.current.deleteTab())
    expect(calls.mutations).toContainEqual(['deleteTab', { id: tabId }])
    expect(calls.navigate).toHaveBeenCalledWith({ to: '/tabs' })
  })
})
