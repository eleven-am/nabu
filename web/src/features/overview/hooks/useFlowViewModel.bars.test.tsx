import { renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

const routing = vi.hoisted(() => ({ search: {} as Record<string, unknown>, routeNavigate: vi.fn(), pageNavigate: vi.fn() }))

vi.mock('@tanstack/react-router', () => ({
  getRouteApi: () => ({ useSearch: () => routing.search, useNavigate: () => routing.routeNavigate }),
  useNavigate: () => routing.pageNavigate,
}))
vi.mock('@/lib/data/hooks', () => ({ useNabuQuery: () => ({ status: 'pending', data: undefined }), viewOf: () => ({ state: 'loading' }) }))
vi.mock('@/lib/clock/clock', () => ({ useNow: () => Date.UTC(2026, 11, 8) }))
vi.mock('./useBalanceTrendViewModel', () => ({ useBalanceTrendViewModel: () => ({ state: 'loading' }) }))

import { useFlowViewModel } from './useFlowViewModel'

const selection = { active: { currency: 'EUR', total: '0', accountsWithoutBalance: 0 }, others: [], currencies: ['EUR'] }

describe('clicking a bar', () => {
  afterEach(() => vi.clearAllMocks())

  it('opens the transactions of that day in the month view', () => {
    routing.search = { frame: 'month', period: '2026-11' }
    const { result } = renderHook(() => useFlowViewModel(selection as never))

    result.current.openBar('2026-11-03')

    expect(routing.pageNavigate).toHaveBeenCalledWith({ to: '/transactions', search: { from: '2026-11-03', to: '2026-11-03' } })
  })

  it('opens that month from the year view', () => {
    routing.search = { frame: 'year', period: '2026' }
    const { result } = renderHook(() => useFlowViewModel(selection as never))

    result.current.openBar('2026-10')

    expect(routing.pageNavigate).not.toHaveBeenCalled()
    expect(routing.routeNavigate).toHaveBeenCalledTimes(1)
  })
})
