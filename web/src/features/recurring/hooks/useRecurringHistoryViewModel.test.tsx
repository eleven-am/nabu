import { act, cleanup, renderHook } from '@testing-library/react'
import { getSnapshot } from '@eleven-am/notifier'
import { announcer } from '@/lib/announce/announcer'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, RecurringPayment, RecurringSeries, Uuid } from '@/lib/contract/types'
import { recurringHistorySheet, useRecurringHistorySheetState } from '../state/historySheet'
import { useRecurringHistoryViewModel } from './useRecurringHistoryViewModel'

const series: RecurringSeries = {
  id: 's-netflix' as Uuid,
  payeeKey: 'netflix',
  name: 'Netflix',
  currency: 'EUR',
  amount: '12.990' as DecimalString,
  frequency: 'monthly',
  pricing: 'fixed',
  standing: 'due',
  timing: 'upcoming',
  status: 'active',
  origin: 'detected',
  lastSeen: '2026-12-01' as IsoDate,
  occurrences: 3,
  priceChange: null,
  priceChangeRecent: false,
  nextExpected: '2027-01-01' as IsoDate,
  category: null,
  logo: null,
}

const marking = vi.hoisted(() => ({ finish: null as ((value: unknown) => void) | null }))

const payment: RecurringPayment = { id: 'p-1' as Uuid, date: '2026-12-01' as IsoDate, amount: '12.990' as DecimalString, currency: 'EUR', accountName: 'Main · 1234' }

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string) => ({ isPending: false, isError: false, error: null, data: name === 'recurringSeriesById' ? series : undefined }),
  useNabuPages: () => ({ items: { isPending: false, isError: false, error: null, data: [payment] }, hasMore: false, loadingMore: false, loadMore: () => undefined }),
  useNabuMutation: () => ({ mutateAsync: () => new Promise((resolve) => (marking.finish = resolve)), isPending: false }),
}))

afterEach(() => {
  cleanup()
  recurringHistorySheet.follow(null)
})

describe('the recurring history sheet', () => {
  it('forgets a pending price switch when it is closed and opened again', () => {
    const { result } = renderHook(() => useRecurringHistoryViewModel())
    act(() => recurringHistorySheet.follow(series.id))
    act(() => {
      void result.current.setAmountVaries(true)
    })
    expect(result.current.amountVaries).toBe(true)

    act(() => {
      recurringHistorySheet.follow(null)
      recurringHistorySheet.follow(series.id)
    })

    expect(result.current.amountVaries).toBe(false)
  })

  it('stays on the series the user moved to when an earlier price switch finishes', async () => {
    const { result } = renderHook(() => ({ view: useRecurringHistoryViewModel(), sheet: useRecurringHistorySheetState() }))
    act(() => recurringHistorySheet.follow(series.id))
    let switching: unknown
    act(() => {
      switching = result.current.view.setAmountVaries(true)
    })

    act(() => {
      recurringHistorySheet.follow(null)
      recurringHistorySheet.follow('s-other' as Uuid)
    })
    await act(async () => {
      marking.finish?.({ id: 's-marked' })
      await switching
    })

    expect(result.current.sheet.seriesId).toBe('s-other')
    expect(getSnapshot(announcer).current?.text).not.toBe('Netflix now varies in amount')
  })
})
