import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, IsoDateTime, Tab, Uuid } from '@/lib/contract/types'
import { ledgerEvent } from '@/features/transactions/data/events.fixture'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { addToTabSheet } from '../state/addSheet'
import { useAddToTabViewModel } from './useAddToTabViewModel'

const tabId = 'a1b2c3d4-0000-4000-8000-000000000001' as Uuid
const first = ledgerEvent({ id: 'e0000000-0000-4000-8000-000000000001' as Uuid, payeeName: 'RH Paris' })
const second = ledgerEvent({ id: 'e0000000-0000-4000-8000-000000000002' as Uuid, payeeName: 'Uber' })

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

const reads = vi.hoisted(() => ({ suggested: [] as unknown[], mutations: [] as [string, unknown][] }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (_name: string, _variables: unknown, enabled = true) => (enabled ? { isPending: false, isError: false, error: null, data: tab, isPlaceholderData: false } : { isPending: true, isError: false, error: null, data: undefined, isPlaceholderData: false }),
  useNabuPages: (_name: string, variables: unknown) => {
    reads.suggested.push(variables)
    return { items: { isPending: false, isError: false, error: null, data: [first, second], isPlaceholderData: false }, hasMore: false, loadingMore: false, loadMore: vi.fn() }
  },
  useNabuMutation: (name: string) => ({
    isPending: false,
    mutateAsync: (variables: unknown) => {
      reads.mutations.push([name, variables])
      return Promise.resolve(true)
    },
  }),
}))

describe('useAddToTabViewModel', () => {
  afterEach(() => addToTabSheet.follow(null))

  it('suggests the tab’s own days until another period is chosen', () => {
    const { result } = renderHook(() => useAddToTabViewModel())
    act(() => addToTabSheet.follow(tabId))

    expect(result.current.period).toEqual({ from: '2026-11-28', to: '2026-12-03' })
    expect(reads.suggested.at(-1)).toEqual({ tabId, from: '2026-11-28', to: '2026-12-03' })

    act(() => result.current.setTo('2026-12-05'))

    expect(reads.suggested.at(-1)).toEqual({ tabId, from: '2026-11-28', to: '2026-12-05' })
  })

  it('adds the ticked transactions and closes', async () => {
    const address = sheetAddressInMemory({ tabSheet: tabId })
    const { result } = renderHook(() => useAddToTabViewModel())
    act(() => addToTabSheet.follow(tabId))

    act(() => result.current.toggle(second.id))
    expect(result.current.selection).toBe('1 of 2 selected')
    expect(result.current.rows).toMatchObject({ state: 'ready', rows: [{ name: 'RH Paris', picked: false }, { name: 'Uber', picked: true }] })
    await act(() => result.current.confirm())

    expect(reads.mutations).toContainEqual(['addToTab', { tabId, eventIds: [second.id] }])
    expect(address.search().tabSheet).toBeUndefined()
  })
})
