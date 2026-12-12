import { describe, expect, it } from 'vitest'
import type { CategoryTotal } from '@/lib/contract/types'
import { monthlyHistoryOf } from '@/lib/data/mappers'
import { allTimeCaption, categoryLines, earliestMonth, monthColumns } from './history'
import type { Period } from './flow'

const dining = { id: 'dining', name: 'Dining', color: '#c80', builtinKey: null }
const serverHistory = {
  monthlyHistory: [
    { year: 2026, month: 12, entries: [{ currency: 'EUR', direction: 'CRDT', total: '3200', count: 1 }, { currency: 'EUR', direction: 'DBIT', total: '8.4', count: 1 }] },
    { year: 2026, month: 11, entries: [{ currency: 'EUR', direction: 'CRDT', total: '3200', count: 1 }, { currency: 'EUR', direction: 'DBIT', total: '411.65', count: 10 }] },
    { year: 2026, month: 2, entries: [] },
    { year: 2025, month: 9, entries: [{ currency: 'EUR', direction: 'DBIT', total: '20', count: 1 }] },
    { year: 2025, month: 8, entries: [] },
  ],
}

const history = monthlyHistoryOf(serverHistory as never)

const categoryTotal = (category: typeof dining | null, total: string, count: number): CategoryTotal => ({ currency: 'EUR', category: category as never, total: total as never, count })
const year2026Totals = [categoryTotal(null, '400', 8), categoryTotal(dining, '20.05', 3)]

const year2026: Period = { frame: 'year', year: 2026, month: 12 }

describe('overview history', () => {
  it('draws a bar for every month of the year up to the latest one', () => {
    const columns = monthColumns(history, year2026, 'EUR', null)
    expect(columns).toHaveLength(12)
    expect(columns[0]).toMatchObject({ key: '2026-01', inflow: 0, outflow: 0 })
    expect(columns[10]).toMatchObject({ key: '2026-11', inflow: 3200, outflow: 411.65 })
    expect(columns[11]).toMatchObject({ key: '2026-12', inflow: 3200, outflow: 8.4 })
  })

  it('draws a bar for every month from the earliest active month to the latest when the period is all time', () => {
    const columns = monthColumns(history, { frame: 'all', year: 2026, month: 12 }, 'EUR', { year: 2025, month: 9 })
    expect(columns).toHaveLength(16)
    expect(columns.at(0)?.key).toBe('2025-09')
    expect(columns.at(-1)?.key).toBe('2026-12')
    expect(columns.find((column) => column.key === '2026-11')).toMatchObject({ inflow: 3200, outflow: 411.65 })
  })

  it('names all time plainly when the fetched history reaches the first payment', () => {
    expect(allTimeCaption(history, { year: 2025, month: 9 })).toBe('All time')
    expect(allTimeCaption(history, null)).toBe('All time')
  })

  it('says the chart is cut short, not that an empty oldest month is all time, when payments started before the window', () => {
    expect(history.find((month) => month.year === 2025 && month.month === 8)?.entries).toEqual([])
    expect(allTimeCaption(history, { year: 2023, month: 3 })).toBe('All time · chart shows the last 24 months')
  })

  it('draws the all time bars from the oldest fetched month when payments started before the window', () => {
    const columns = monthColumns(history, { frame: 'all', year: 2026, month: 12 }, 'EUR', { year: 2023, month: 3 })
    expect(columns.at(0)?.key).toBe('2025-08')
    expect(columns.at(-1)?.key).toBe('2026-12')
  })

  it('keeps the order the server sends and names the uncategorised line', () => {
    expect(categoryLines(year2026Totals).map((line) => [line.key, line.name, line.total])).toEqual([
      ['none', 'Uncategorised', '400'],
      ['dining', 'Dining', '20.05'],
    ])
  })

  it('weighs each category against the largest one', () => {
    const lines = categoryLines(year2026Totals)
    expect(lines[0]).toMatchObject({ key: 'none', weight: 1 })
    expect(lines[1]?.weight).toBeCloseTo(20.05 / 400)
  })


  it('finds the oldest month that has money moving', () => {
    expect(earliestMonth(history)).toEqual({ year: 2025, month: 9 })
    expect(earliestMonth([])).toBeNull()
  })

  it('labels each bar with its month and exact amounts', () => {
    expect(monthColumns(history, year2026, 'EUR', null)[10]?.tip).toEqual({
      title: 'November 2026',
      rows: [
        { label: 'Received', value: '€3,200.00' },
        { label: 'Spent', value: '€411.65' },
      ],
    })
  })

  it('keeps a month whose refunds exceed its spending visible in the figures without drawing a negative bar', () => {
    const refundMonth = monthlyHistoryOf({ monthlyHistory: [{ year: 2026, month: 12, entries: [{ currency: 'EUR', direction: 'DBIT', total: '-210.15', count: 1 }] }] } as never)
    const [column] = monthColumns(refundMonth, { frame: 'year', year: 2026, month: 12 }, 'EUR', null).slice(-1)
    const [line] = categoryLines([categoryTotal(dining, '-210.15', 1)])

    expect(column).toMatchObject({ outflow: 0 })
    expect(column?.tip?.rows[1]).toEqual({ label: 'Spent', value: '-€210.15' })
    expect(line).toMatchObject({ key: 'dining', total: '-210.15', weight: 0 })
  })
})
