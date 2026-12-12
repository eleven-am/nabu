import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const reads = vi.hoisted(() => ({ asked: [] as { name: string; variables: unknown; enabled: boolean }[], search: {} as Record<string, unknown> }))
const settled = (data: unknown) => ({ status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data })
const dining = { id: 'dining', name: 'Dining', color: '#c80', builtinKey: null }

vi.mock('@tanstack/react-router', () => ({
  getRouteApi: () => ({ useSearch: () => reads.search, useNavigate: () => vi.fn() }),
  useNavigate: () => vi.fn(),
}))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown, enabled = true) => {
    reads.asked.push({ name, variables, enabled })
    if (name === 'activityStart') return settled(null)
    if (name === 'categoryTotals')
      return settled({
        categories: [
          { currency: 'EUR', category: null, total: '400', count: 8 },
          { currency: 'EUR', category: dining, total: '20.05', count: 3 },
        ],
        coverage: 37,
      })
    return settled([])
  },
}))
vi.mock('./useMonthlyHistory', () => ({
  useMonthlyHistory: () => ({
    history: [
      { year: 2026, month: 11, entries: [{ currency: 'EUR', direction: 'debit', total: '411.65', count: 10 }] },
      { year: 2026, month: 12, entries: [{ currency: 'EUR', direction: 'debit', total: '8.4', count: 1 }] },
    ],
    view: { state: 'ready' },
  }),
}))
vi.mock('@/lib/clock/clock', () => ({ useNow: () => Date.UTC(2026, 11, 8) }))
vi.mock('./useBalanceTrendViewModel', () => ({ useBalanceTrendViewModel: () => ({ state: 'loading' }) }))

import { useFlowViewModel } from './useFlowViewModel'

const selection = { active: { currency: 'EUR', total: '0', accountsWithoutBalance: 0 }, others: [], currencies: ['EUR'] }

function lastCategoryRead() {
  return reads.asked.filter((read) => read.name === 'categoryTotals').at(-1)
}

describe('category breakdown of a period', () => {
  beforeEach(() => {
    reads.asked = []
  })

  it('shows the categories in the order the server sends and the coverage the server works out', () => {
    reads.search = { frame: 'year', period: '2026' }
    const { result } = renderHook(() => useFlowViewModel(selection as never))

    expect(lastCategoryRead()).toMatchObject({ variables: { currency: 'EUR', from: '2026-01-01', to: '2026-12-08' }, enabled: true })
    const view = result.current.view as { state: string; categories: { key: string; total: string }[]; coverage: number | null }
    expect(view.state).toBe('ready')
    expect(view.categories.map((line) => [line.key, line.total])).toEqual([
      ['none', '400'],
      ['dining', '20.05'],
    ])
    expect(view.coverage).toBe(37)
  })

  it('asks the server for the categories of the month being shown', () => {
    reads.search = { frame: 'month', period: '2026-11' }
    renderHook(() => useFlowViewModel(selection as never))

    expect(lastCategoryRead()).toMatchObject({ variables: { currency: 'EUR', from: '2026-11-01', to: '2026-11-30' }, enabled: true })
  })
})
