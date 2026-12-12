import { describe, expect, it } from 'vitest'
import type { DecimalString, IsoDate, IsoDateTime, Tab, Uuid } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { suggestionPeriodOf, tabDetailOf, tabListItemOf, tabSpanOf } from './mappers'

const date = (value: string) => value as IsoDate

function tab(change: Partial<Tab> = {}): Tab {
  return {
    id: 'a1b2c3d4-0000-4000-8000-000000000001' as Uuid,
    name: 'London & Paris',
    note: 'Trip with my best friend',
    createdAt: '2026-12-01T10:00:00Z' as IsoDateTime,
    updatedAt: '2026-12-01T10:00:00Z' as IsoDateTime,
    first: date('2026-11-28'),
    last: date('2026-12-03'),
    count: 31,
    days: 6,
    totals: [{ currency: 'EUR', spent: '963.53' as DecimalString, received: '0' as DecimalString }],
    ...change,
  }
}

describe('tab mapping', () => {
  it('spans the first to the last transaction, giving the year once when it does not change', () => {
    expect(tabSpanOf(tab())).toBe(`${formatDay(date('2026-11-28'))} – ${formatDay(date('2026-12-03'), true)}`)
    expect(tabSpanOf(tab({ first: date('2025-12-28') }))).toBe(`${formatDay(date('2025-12-28'), true)} – ${formatDay(date('2026-12-03'), true)}`)
    expect(tabSpanOf(tab({ first: date('2026-12-03') }))).toBe(formatDay(date('2026-12-03'), true))
    expect(tabSpanOf(tab({ first: null, last: null }))).toBeNull()
  })

  it('lists a tab with its span, count and what was spent', () => {
    expect(tabListItemOf(tab())).toEqual({ id: tab().id, name: 'London & Paris', summary: `${tabSpanOf(tab())} · 31 transactions`, spent: [{ amount: '963.53', currency: 'EUR' }] })
    expect(tabListItemOf(tab({ first: null, last: null, count: 0, totals: [] })).summary).toBe('No transactions yet')
  })

  it('heads a tab with its note and span, and prints it only once it holds a transaction', () => {
    expect(tabDetailOf(tab())).toMatchObject({ note: 'Trip with my best friend', span: tabSpanOf(tab()), count: 31, days: 6, printable: true })
    expect(tabDetailOf(tab({ note: null, first: null, last: null, count: 0, days: 0, totals: [] }))).toMatchObject({ note: null, span: 'No transactions yet', spent: [], printable: false })
  })

  it('suggests the tab’s own days, or this month so far for an empty tab, unless a period was chosen', () => {
    const today = date('2026-12-12')
    expect(suggestionPeriodOf(tab(), {}, today)).toEqual({ from: '2026-11-28', to: '2026-12-03' })
    expect(suggestionPeriodOf(tab({ first: null, last: null }), {}, today)).toEqual({ from: '2026-12-01', to: '2026-12-12' })
    expect(suggestionPeriodOf(tab(), { to: date('2026-12-05') }, today)).toEqual({ from: '2026-11-28', to: '2026-12-05' })
  })
})
