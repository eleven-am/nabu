import { renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { BalanceTrend, DecimalString, IsoDate } from '@/lib/contract/types'
import { useBalanceTrendViewModel } from './useBalanceTrendViewModel'
import type { FlowRange } from '../data/flow'

const query = vi.hoisted(() => ({ ask: vi.fn(), data: [] as unknown[] }))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown, enabled = true) => {
    query.ask(name, variables, enabled)
    return { data: enabled ? query.data : undefined, isPending: !enabled, isError: false, error: null }
  },
}))

const month: FlowRange = { by: 'bookingDate', from: '2026-12-01' as IsoDate, to: '2026-12-07' as IsoDate, starts: [] }
const year: FlowRange = { by: 'bookingMonth', from: '2026-01-01' as IsoDate, to: '2026-12-07' as IsoDate, starts: [] }

function trend(currency: string, ...totals: string[]): BalanceTrend {
  return { currency, points: totals.map((total, index) => ({ date: `2026-12-0${index + 1}` as IsoDate, total: total as DecimalString })) }
}

describe('useBalanceTrendViewModel', () => {
  beforeEach(() => {
    query.ask.mockClear()
    query.data = [trend('EUR', '100', '110'), trend('USD', '7', '8')]
  })

  it('asks for the range and step of the selected frame', () => {
    const { rerender } = renderHook(({ frame, range }) => useBalanceTrendViewModel('EUR', frame, range, true), { initialProps: { frame: 'month' as const, range: month } })
    expect(query.ask).toHaveBeenLastCalledWith('balanceTrend', { from: '2026-12-01', to: '2026-12-07', step: 'day' }, true)

    rerender({ frame: 'year' as never, range: year })
    expect(query.ask).toHaveBeenLastCalledWith('balanceTrend', { from: '2026-01-01', to: '2026-12-07', step: 'week' }, true)
  })

  it('shows only the selected currency', () => {
    const { result, rerender } = renderHook(({ currency }) => useBalanceTrendViewModel(currency, 'month', month, true), { initialProps: { currency: 'EUR' } })
    expect(result.current).toMatchObject({ state: 'ready', values: ['100', '110'] })

    rerender({ currency: 'USD' })
    expect(result.current).toMatchObject({ state: 'ready', values: ['7', '8'] })
  })

  it('does not ask, and stays loading, until the range is known', () => {
    const { result } = renderHook(() => useBalanceTrendViewModel('EUR', 'all', year, false))

    expect(query.ask).toHaveBeenLastCalledWith('balanceTrend', { from: '2026-01-01', to: '2026-12-07', step: 'week' }, false)
    expect(result.current).toEqual({ state: 'loading' })
  })
})
