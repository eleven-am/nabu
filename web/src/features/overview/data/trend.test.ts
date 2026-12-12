import { describe, expect, it } from 'vitest'
import type { BalanceTrend, DecimalString, IsoDate } from '@/lib/contract/types'
import { periodOf, periodRange } from './flow'
import { toTrendLine, trendWindowOf } from './trend'

const now = Date.UTC(2026, 11, 7, 9)

function trend(currency: string, ...points: [string, string][]): BalanceTrend {
  return { currency, points: points.map(([date, total]) => ({ date: date as IsoDate, total: total as DecimalString })) }
}

function windowFor(frame: 'month' | 'year' | 'all', key: string | undefined, earliest: { year: number; month: number } | null = null) {
  const period = periodOf(frame, key, now)
  return trendWindowOf(frame, periodRange(period, now, earliest))
}

describe('balance trend window', () => {
  it('follows the current month day by day up to today', () => {
    expect(windowFor('month', undefined)).toEqual({ from: '2026-12-01', to: '2026-12-07', step: 'day' })
  })

  it('follows a past month in full, day by day', () => {
    expect(windowFor('month', '2026-02')).toEqual({ from: '2026-02-01', to: '2026-02-28', step: 'day' })
  })

  it('follows the current year week by week up to today', () => {
    expect(windowFor('year', undefined)).toEqual({ from: '2026-01-01', to: '2026-12-07', step: 'week' })
  })

  it('follows a past year in full, week by week', () => {
    expect(windowFor('year', '2025')).toEqual({ from: '2025-01-01', to: '2025-12-31', step: 'week' })
  })

  it('covers all time from the earliest month week by week within two years', () => {
    expect(windowFor('all', undefined, { year: 2025, month: 3 })).toEqual({ from: '2025-03-01', to: '2026-12-07', step: 'week' })
  })

  it('stays weekly for all time', () => {
    expect(windowFor('all', undefined, { year: 2024, month: 11 })).toEqual({ from: '2024-11-01', to: '2026-12-07', step: 'week' })
  })
})

describe('balance trend line', () => {
  const trends = [trend('EUR', ['2026-12-01', '100'], ['2026-12-02', '120.5'], ['2026-12-03', '90']), trend('USD', ['2026-12-01', '7'], ['2026-12-02', '8'])]

  it('plots only the selected currency, oldest first', () => {
    expect(toTrendLine(trends, 'EUR', 'day')?.values).toEqual(['100', '120.5', '90'])
    expect(toTrendLine(trends, 'USD', 'day')?.values).toEqual(['7', '8'])
  })

  it('labels a daily point with its date and the formatted balance', () => {
    const line = toTrendLine(trends, 'EUR', 'day')

    expect(line?.tips).toHaveLength(3)
    expect(line?.tips[1]).toEqual({ title: '2 Dec 2026', rows: [{ label: 'Balance', value: '€120.50' }] })
  })

  it('labels a weekly point with the week it starts', () => {
    expect(toTrendLine([trend('EUR', ['2026-03-03', '10'], ['2026-03-10', '20'])], 'EUR', 'week')?.tips[0]?.title).toBe('Week of 3 Mar')
  })

  it('labels a monthly point with its month and year', () => {
    expect(toTrendLine([trend('EUR', ['2026-03-01', '10'], ['2026-04-01', '20'])], 'EUR', 'month')?.tips[1]?.title).toBe('April 2026')
  })

  it('has no line for a currency without a trend', () => {
    expect(toTrendLine(trends, 'GBP', 'day')).toBeNull()
  })

  it('has no line when a single point cannot draw one', () => {
    expect(toTrendLine([trend('EUR', ['2026-12-01', '100'])], 'EUR', 'day')).toBeNull()
  })
})
