import { describe, expect, it } from 'vitest'
import { formatDay } from '@/lib/dates/format'
import type { Category, DecimalString, IsoDate, PayeeProfile, PayeeSummary, Uuid } from '@/lib/contract/types'
import { ledgerEvent } from '@/features/transactions/data/events.fixture'
import { payeeViewOf } from './payee'

const today = '2026-12-09' as IsoDate
const money = (value: string) => value as DecimalString
const day = (value: string) => value as IsoDate

const groceries: Category = { id: 'c-groceries' as Uuid, name: 'Groceries', color: 'olive', builtinKey: 'groceries' }
const travel: Category = { id: 'c-travel' as Uuid, name: 'Travel', color: 'cobalt', builtinKey: null }

const chartMonths = (first: number) => Array.from({ length: 12 }, (_, index) => day(new Date(Date.UTC(2026, first + index, 1)).toISOString().slice(0, 10)))

const summary: PayeeSummary = {
  chartMonths: chartMonths(0),
  currencies: [
    { currency: 'USD', paid: money('9.000'), received: money('0.000'), paidThisYear: money('0'), receivedThisYear: money('0'), count: 1 },
    { currency: 'EUR', paid: money('50.000'), received: money('0.000'), paidThisYear: money('25.000'), receivedThisYear: money('0.000'), count: 3 },
  ],
  months: [
    { month: day('2026-12-01'), currency: 'EUR', paid: money('12.340'), received: money('0.000') },
    { month: day('2026-01-01'), currency: 'EUR', paid: money('-5.000'), received: money('0.000') },
    { month: day('2026-12-01'), currency: 'USD', paid: money('9.000'), received: money('0.000') },
  ],
  span: { count: 4, first: day('2025-06-10'), last: day('2026-12-01') },
}

const profile: PayeeProfile = { aliases: [], ownAccount: false, category: groceries, stats: { leading: 'paid', paidAny: true, receivedAny: false } }

function event(id: number, date: string, overrides: Parameters<typeof ledgerEvent>[0] = {}) {
  return ledgerEvent({ id: `00000000-0000-0000-0000-${String(id).padStart(12, '0')}` as Uuid, date: day(date), ...overrides })
}

function viewOf(overrides: Partial<Parameters<typeof payeeViewOf>[0]> = {}) {
  return payeeViewOf({ payeeKey: 'sncf', events: [event(1, '2026-12-01', { category: groceries })], summary, profile, series: [], today, totals: null, ...overrides })
}

describe('a payee summary', () => {
  it('shows the server totals, leading with the currency used most', () => {
    const stats = viewOf()?.stats

    expect(stats?.totals.map((total) => [total.currency, total.paid, total.paidThisYear])).toEqual([
      ['EUR', '50.000', '25.000'],
      ['USD', '9.000', '0'],
    ])
    expect(stats?.leading).toBe('paid')
    expect([stats?.count, stats?.span]).toEqual([4, `${formatDay('2025-06-10' as IsoDate, true)} – ${formatDay('2026-12-01' as IsoDate, true)}`])
  })

  it('takes which way the money leads, and whether any was paid or received, from the server', () => {
    const fromServer = { ...profile, stats: { leading: 'received', paidAny: false, receivedAny: true } } as const

    expect(viewOf({ profile: fromServer })?.stats).toMatchObject({ leading: 'received', paidAny: false, receivedAny: true })
  })

  it('has no stats when the server counts no money with the payee', () => {
    expect(viewOf({ profile: { ...profile, stats: null } })?.stats).toBeNull()
  })

  it('charts the server months of the main currency over the twelve months ending this month', () => {
    const columns = viewOf()?.stats?.chart.columns

    expect(columns).toHaveLength(12)
    expect(columns?.[0]).toMatchObject({ key: '2026-01', outflow: 0 })
    expect(columns?.at(-1)).toMatchObject({ key: '2026-12', outflow: 12.34, active: true })
  })

  it('charts the window the server chose from the viewer day, not the browser clock', () => {
    const columns = viewOf({ summary: { ...summary, chartMonths: chartMonths(1) } })?.stats?.chart.columns

    expect(columns?.[0]).toMatchObject({ key: '2026-02' })
    expect(columns?.at(-2)).toMatchObject({ key: '2026-12', outflow: 12.34, active: false })
    expect(columns?.at(-1)).toMatchObject({ key: '2027-01', outflow: 0, active: true })
  })

  it('labels the chart the way the overview chart does', () => {
    const tip = viewOf()?.stats?.chart.columns.at(-1)?.tip

    expect(tip?.rows.map((row) => row.label)).toEqual(['Received', 'Spent'])
  })

  it('shows the category the server settled on for the payee', () => {
    const filed = viewOf({ profile: { ...profile, category: travel } })

    expect([filed?.category.name, filed?.categoryId]).toEqual(['Travel', travel.id])
    expect(viewOf({ profile: { ...profile, category: null } })?.category.name).toBe('Uncategorised')
  })

  it('lists the aliases the server found, even one no loaded payment shows', () => {
    const merged = viewOf({ profile: { ...profile, aliases: [{ payeeKey: 'sncfvoyages', name: 'SNCF Voyages', source: 'user' }] } })

    expect(merged?.aliases).toEqual([{ payeeKey: 'sncfvoyages', name: 'SNCF Voyages' }])
  })

  it('reads the website the server stored with the logo', () => {
    const view = viewOf({ events: [event(1, '2026-12-01', { logo: { url: '/v1/logo/sncf-connect.com', website: 'sncf-connect.com' } })] })

    expect([view?.logoUrl, view?.website]).toEqual(['/v1/logo/sncf-connect.com', 'sncf-connect.com'])
    expect(viewOf()?.website).toBeNull()
  })

  it('has no figures for a payee with nothing counted, such as an own account', () => {
    const moves = viewOf({ events: [event(1, '2026-12-01', { kind: 'move' })], summary: { currencies: [], chartMonths: chartMonths(0), months: [], span: null }, profile: { ...profile, ownAccount: true } })

    expect(moves?.stats).toBeNull()
    expect(moves?.ownAccount).toBe(true)
    expect(viewOf({ events: [event(1, '2026-12-01', { kind: 'move' })] })?.ownAccount).toBe(false)
  })

  it('is empty when the payee has no transactions', () => {
    expect(viewOf({ events: [] })).toBeNull()
  })
})
