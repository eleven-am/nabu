import { describe, expect, it, vi } from 'vitest'
import type { ViewState } from '@/ui/StateView'
import type { DecimalString, IsoDate } from '@/lib/contract/types'
import { captionOf, inFrame,
  dayColumns, isEarliest, isLatest, periodKey, periodOf, periodRange, rangeOf, readyWhenAll, stepPeriod } from './flow'

const ready: ViewState<object> = { state: 'ready' }
const now = Date.UTC(2026, 11, 7, 9)

describe('flow view state', () => {
  it('shows the first failure instead of waiting on a loading query', () => {
    const build = vi.fn(() => ({}))
    const failed: ViewState<object> = { state: 'error', failure: { kind: 'network' } }
    expect(readyWhenAll([{ state: 'loading' }, failed], build)).toBe(failed)
    expect(build).not.toHaveBeenCalled()
  })

  it('loads while any query is loading', () => {
    expect(readyWhenAll([ready, { state: 'loading' }, ready], () => ({}))).toEqual({ state: 'loading' })
  })

  it('builds the view when every query is ready', () => {
    expect(readyWhenAll([ready, ready, ready], () => ({ flow: 1 }))).toEqual({ state: 'ready', flow: 1 })
  })

  it('keeps the view on screen with the refresh failure of a query that still has its data', () => {
    const stale: ViewState<object> = { state: 'ready', refreshFailure: { kind: 'network' } }
    expect(readyWhenAll([ready, stale], () => ({ flow: 1 }))).toEqual({ state: 'ready', flow: 1, refreshFailure: { kind: 'network' } })
  })

  it('marks the view as updating while any query shows its previous result', () => {
    const standingIn: ViewState<object> = { state: 'ready', updating: true }
    expect(readyWhenAll([ready, standingIn], () => ({ flow: 1 }))).toEqual({ state: 'ready', flow: 1, updating: true })
  })
})

describe('periods', () => {
  it('opens on the current month or year', () => {
    expect(periodOf('month', undefined, now)).toEqual({ frame: 'month', year: 2026, month: 12 })
    expect(periodKey(periodOf('year', undefined, now))).toBe('2026')
  })

  it('reads a chosen month and never goes past today', () => {
    expect(periodKey(periodOf('month', '2025-11', now))).toBe('2025-11')
    expect(periodKey(periodOf('month', '2027-01', now))).toBe('2026-12')
    expect(periodKey(periodOf('month', '2025-13', now))).toBe('2026-12')
  })

  it('steps across the turn of a year', () => {
    expect(periodKey(stepPeriod(periodOf('month', '2026-01', now), -1))).toBe('2025-12')
    expect(periodKey(stepPeriod(periodOf('year', '2026', now), -1))).toBe('2025')
  })

  it('keeps the year when switching frames', () => {
    expect(periodKey(inFrame(periodOf('month', '2025-11', now), 'year', now))).toBe('2025')
    expect(periodKey(inFrame(periodOf('year', '2025', now), 'month', now))).toBe('2025-12')
    expect(periodKey(inFrame(periodOf('year', '2026', now), 'month', now))).toBe('2026-12')
  })

  it('stops at the current period and at the oldest month with data', () => {
    expect(isLatest(periodOf('month', undefined, now), now)).toBe(true)
    expect(isLatest(periodOf('month', '2026-11', now), now)).toBe(false)
    expect(isEarliest(periodOf('month', '2025-09', now), { year: 2025, month: 9 })).toBe(true)
    expect(isEarliest(periodOf('month', '2025-10', now), { year: 2025, month: 9 })).toBe(false)
    expect(isEarliest(periodOf('year', '2025', now), { year: 2025, month: 9 })).toBe(true)
  })

  it('covers a past month in full and the current month up to today', () => {
    expect(periodRange(periodOf('month', '2026-11', now), now, null)).toMatchObject({ from: '2026-11-01', to: '2026-11-30' })
    expect(rangeOf('month', now).starts).toHaveLength(7)
    expect(periodRange(periodOf('year', '2025', now), now, null)).toMatchObject({ from: '2025-01-01', to: '2025-12-31' })
  })

  it('names the period', () => {
    expect(captionOf(periodOf('month', undefined, now), now)).toBe('December so far')
    expect(captionOf(periodOf('month', '2025-11', now), now)).toBe('November 2025')
    expect(captionOf(periodOf('year', '2025', now), now)).toBe('2025')
  })
})

describe('the all-time period', () => {
  const earliest = { year: 2025, month: 3 }

  it('runs from the earliest month with data to today', () => {
    expect(periodRange(periodOf('all', undefined, now), now, earliest)).toMatchObject({ by: 'bookingMonth', from: '2025-03-01', to: '2026-12-07' })
  })

  it('starts this month while no month has data', () => {
    expect(periodRange(periodOf('all', undefined, now), now, null)).toMatchObject({ from: '2026-12-01', to: '2026-12-07' })
  })

  it('is named, never steps and is both the earliest and the latest period', () => {
    const all = periodOf('all', undefined, now)
    expect(captionOf(all, now)).toBe('All time')
    expect(stepPeriod(all, -1)).toBe(all)
    expect(isLatest(all, now)).toBe(true)
    expect(isEarliest(all, earliest)).toBe(true)
  })

  it('returns to the current month or year when the frame changes', () => {
    const all = periodOf('all', undefined, now)
    expect(periodKey(inFrame(all, 'month', now))).toBe('2026-12')
    expect(periodKey(inFrame(all, 'year', now))).toBe('2026')
    expect(inFrame(periodOf('year', '2025', now), 'all', now).frame).toBe('all')
  })
})

describe('month bars', () => {
  it('gives each day of the month its own bar with that day\'s exact amounts', () => {
    const range = periodRange(periodOf('month', '2026-11', now), now, null)
    const groups = [
      { key: { bucket: '2026-11-02' as IsoDate, direction: 'debit' as const, transfer: false }, sum: { amount: '10.10' as DecimalString } },
      { key: { bucket: '2026-11-03' as IsoDate, direction: 'debit' as const, transfer: false }, sum: { amount: '0.20' as DecimalString } },
      { key: { bucket: '2026-11-03' as IsoDate, direction: 'credit' as const, transfer: false }, sum: { amount: '100' as DecimalString } },
    ]
    const columns = dayColumns(range, groups, 'EUR')
    expect(columns).toHaveLength(30)
    expect(columns[2]).toMatchObject({ key: '2026-11-03', label: '3', tip: { title: '3 Nov 2026', rows: [{ label: 'Received', value: '€100.00' }, { label: 'Spent', value: '€0.20' }] } })
    expect(columns[0]?.inflow).toBe(0)
  })
})
