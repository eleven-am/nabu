import { renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

type SearchUpdate = { search: (previous: Record<string, string>) => Record<string, string | undefined> }

const reads = vi.hoisted(() => ({ navigate: vi.fn(), search: {} as Record<string, string>, asked: [] as [string, unknown][] }))
const emptyView = { month: '2026-12-01', groups: [], hidden: 0, summary: [], searching: false, matched: 0, following: 0, empty: true }

const navigations = () => reads.navigate.mock.calls.map(([options]) => options as SearchUpdate)

vi.mock('@tanstack/react-router', () => ({ getRouteApi: () => ({ useSearch: () => reads.search, useNavigate: () => reads.navigate }) }))
vi.mock('@/lib/clock/clock', () => ({ useNow: () => Date.UTC(2026, 11, 9) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown) => {
    reads.asked.push([name, variables])
    return { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: emptyView }
  },
  useNabuPages: (name: string, variables: unknown) => {
    reads.asked.push([name, variables])
    return { items: { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [] }, hasMore: false, loadingMore: false, loadMore: vi.fn() }
  },
  useNabuMutation: () => ({ mutateAsync: vi.fn(), isPending: false }),
}))

import { useRecurringViewModel } from './useRecurringViewModel'

describe('recurring view', () => {
  it('keeps the scroll position while the search changes', () => {
    const { result } = renderHook(() => useRecurringViewModel())

    result.current.setQuery('netflix')
    result.current.setQuery('')

    expect(reads.navigate).toHaveBeenCalledTimes(2)
    for (const [options] of reads.navigate.mock.calls) expect(options).toMatchObject({ resetScroll: false })
  })

  it('shows every group until a filter is chosen, and keeps the search when the filter changes', () => {
    reads.navigate.mockReset()
    reads.search = { q: 'gym' }
    const { result } = renderHook(() => useRecurringViewModel())

    expect(result.current.show).toBe('all')
    result.current.setShow('maybe')
    result.current.setShow('all')

    const [toMaybe, toAll] = navigations()
    expect(toMaybe?.search({ q: 'gym' })).toEqual({ q: 'gym', show: 'maybe' })
    expect(toAll?.search({ q: 'gym', show: 'maybe' })).toEqual({ q: 'gym', show: undefined })
  })

  it('keeps the filter when the search changes', () => {
    reads.navigate.mockReset()
    reads.search = { show: 'due' }
    const { result } = renderHook(() => useRecurringViewModel())

    expect(result.current.show).toBe('due')
    result.current.setQuery('rent')

    const [options] = navigations()
    expect(options?.search({ show: 'due' })).toEqual({ show: 'due', q: 'rent' })
  })

  it('asks the server for the chosen filter and search instead of grouping in the browser', () => {
    reads.asked = []
    reads.search = { q: 'gym', show: 'maybe' }

    renderHook(() => useRecurringViewModel())

    expect(reads.asked).toContainEqual(['recurringView', { show: 'maybe', search: 'gym' }])
    expect(reads.asked).toContainEqual(['recurringEntries', { show: 'maybe', search: 'gym' }])
    expect(reads.asked.map(([name]) => name)).not.toContain('recurringSeries')
  })
})
