import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const reads = vi.hoisted(() => ({ asked: [] as { name: string; variables: unknown; enabled: boolean }[], activityStart: null as string | null, activityKnown: true, navigate: vi.fn() }))
const settled = (data: unknown) => ({ status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data })
const waiting = { status: 'pending', isSuccess: false, isPending: true, isError: false, error: null, data: undefined }

vi.mock('@tanstack/react-router', () => ({
  getRouteApi: () => ({ useSearch: () => ({ frame: 'all' }), useNavigate: () => reads.navigate }),
  useNavigate: () => vi.fn(),
}))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown, enabled = true) => {
    reads.asked.push({ name, variables, enabled })
    if (name === 'activityStart') return reads.activityKnown ? settled(reads.activityStart) : waiting
    if (name === 'categoryTotals') return settled({ categories: [{ currency: 'EUR', category: null, total: '4', count: 1 }], coverage: null })
    return settled([])
  },
}))
vi.mock('./useMonthlyHistory', () => ({ useMonthlyHistory: () => ({ history: [{ year: 2025, month: 1, entries: [] }, { year: 2026, month: 12, entries: [] }], view: { state: 'ready' } }) }))
vi.mock('@/lib/clock/clock', () => ({ useNow: () => Date.UTC(2026, 11, 8) }))
vi.mock('./useBalanceTrendViewModel', () => ({ useBalanceTrendViewModel: () => ({ state: 'loading' }) }))

import { useFlowViewModel } from './useFlowViewModel'

const selection = { active: { currency: 'EUR', total: '0', accountsWithoutBalance: 0 }, others: [], currencies: ['EUR'] }

describe('all time flow', () => {
  beforeEach(() => {
    reads.asked = []
    reads.activityKnown = true
  })

  it('waits for the month of the first payment before asking for all-time totals and categories', () => {
    reads.activityKnown = false
    const { result } = renderHook(() => useFlowViewModel(selection as never))
    const totals = reads.asked.filter((read) => read.name === 'transactionGroups' && (read.variables as { by: unknown }).by === null)
    const categories = reads.asked.filter((read) => read.name === 'categoryTotals')
    expect(totals.length).toBeGreaterThan(0)
    expect(categories.length).toBeGreaterThan(0)
    expect([...totals, ...categories].every((read) => !read.enabled)).toBe(true)
    expect(result.current.view).toEqual({ state: 'loading' })
  })

  it('totals everything from the month of the first payment, even beyond the history window', () => {
    reads.activityStart = '2023-03-01'
    const { result } = renderHook(() => useFlowViewModel(selection as never))
    const totals = reads.asked.filter((read) => read.name === 'transactionGroups' && (read.variables as { by: unknown }).by === null).at(-1)
    expect(totals).toMatchObject({ variables: { from: '2023-03-01', to: '2026-12-08' }, enabled: true })
    expect(result.current.span).toEqual({ from: '2023-03-01', to: '2026-12-08' })
  })

  it('breaks the same all-time span down by category and says the chart alone is cut short', () => {
    reads.activityStart = '2023-03-01'
    const { result } = renderHook(() => useFlowViewModel(selection as never))
    const categories = reads.asked.filter((read) => read.name === 'categoryTotals').at(-1)
    expect(categories).toMatchObject({ variables: { currency: 'EUR', from: '2023-03-01', to: '2026-12-08' }, enabled: true })
    expect(result.current.view).toMatchObject({ state: 'ready', categories: [{ key: 'none', total: '4' }] })
    expect(result.current.caption).toBe('All time · chart shows the last 24 months')
  })

  it('keeps the scroll position when the period, chart or currency changes', () => {
    reads.activityStart = '2023-03-01'
    reads.navigate.mockClear()
    const { result } = renderHook(() => useFlowViewModel(selection as never))

    result.current.previous()
    result.current.next()
    result.current.setFrame('month')
    result.current.setChart('balance')
    result.current.setCurrency('USD')

    expect(reads.navigate).toHaveBeenCalledTimes(5)
    for (const [options] of reads.navigate.mock.calls) expect(options).toMatchObject({ resetScroll: false })
  })
})
