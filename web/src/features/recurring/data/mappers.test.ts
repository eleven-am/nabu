import { describe, expect, it } from 'vitest'
import type { DecimalString, IsoDate, RecurringEntry, RecurringGroupKind, RecurringSeries, RecurringTotal, RecurringView, UpcomingBills, Uuid } from '@/lib/contract/types'
import type { SeriesView } from './mappers'
import { recurringPageOf, seriesDetailOf, toUpcomingBills } from './mappers'

function series(overrides: Partial<RecurringSeries>): RecurringSeries {
  return {
    id: 'r1' as Uuid,
    payeeKey: 'electricity',
    name: 'Vattenfall',
    currency: 'EUR',
    amount: '8.400' as DecimalString,
    frequency: 'monthly',
    pricing: 'fixed',
    standing: 'due',
    timing: 'upcoming',
    status: 'active',
    origin: 'detected',
    lastSeen: '2026-11-05' as IsoDate,
    occurrences: 5,
    priceChange: null,
    priceChangeRecent: false,
    nextExpected: '2026-12-05' as IsoDate,
    category: null,
    logo: null,
    ...overrides,
  }
}

type ServerGroups = { groups?: { kind: RecurringGroupKind; series: RecurringSeries[] }[] }

function serverView({ groups = [], ...overrides }: Partial<Omit<RecurringView, 'groups'>> & ServerGroups): { view: RecurringView; entries: RecurringEntry[] } {
  return {
    view: {
      month: '2026-12-01' as IsoDate,
      groups: groups.filter((group) => group.kind !== 'hidden').map((group) => group.kind),
      hidden: 0,
      summary: [],
      searching: false,
      matched: 0,
      following: 0,
      empty: false,
      ...overrides,
    },
    entries: groups.flatMap((group) => group.series.map((series) => ({ group: group.kind, series }))),
  }
}

function pageOf(server: { view: RecurringView; entries: RecurringEntry[] }, today: IsoDate) {
  return recurringPageOf(server.view, server.entries, today)
}

const total = (kind: RecurringTotal['kind'], totals: RecurringTotal['totals'], omitted = 0): RecurringTotal => ({ kind, totals, omitted })

const grouped = (kind: RecurringGroupKind, entry: RecurringSeries, today: IsoDate) => pageOf(serverView({ groups: [{ kind, series: [entry] }] }), today)?.groups[0]?.entries[0]

const firstActive = (entry: RecurringSeries, today = '2026-12-01' as IsoDate) => grouped('to_pay', entry, today)

describe('recurring series view', () => {
  it('shows the amount of the latest payment and when it was paid', () => {
    expect(firstActive(series({}))).toMatchObject({ amount: '8.400', lastSeen: '2026-11-05' })
  })

  it('shows the series name from the server', () => {
    expect(firstActive(series({}))?.name).toBe('Vattenfall')
  })

  it('says a payment is overdue with the day it was expected when the server says so', () => {
    const overdue = grouped('maybe', series({ standing: 'late', timing: 'overdue' }), '2026-12-01' as IsoDate) as SeriesView

    expect(overdue.timing).toBe('Overdue since 5 Dec')
  })

  it('counts an upcoming payment from its expected day', () => {
    expect(firstActive(series({}), '2026-12-05' as IsoDate)?.timing).toBe('next today, 5 Dec')
    expect(firstActive(series({}), '2026-12-02' as IsoDate)?.timing).toBe('next in 3 days, 5 Dec')
  })

  it('does not call a payment overdue after its expected day unless the server says so', () => {
    expect(firstActive(series({ timing: 'awaiting' }), '2026-12-20' as IsoDate)?.timing).toBe('expected 5 Dec')
  })

  it('says when a payment made this month was paid and when the next one is', () => {
    expect(firstActive(series({ timing: 'paid', lastSeen: '2026-12-02' as IsoDate, nextExpected: '2027-01-02' as IsoDate }), '2026-12-08' as IsoDate)?.timing).toBe('paid 2 Dec · next 2 Jan 2027')
  })

  it('gives a series the same timing on the list and in its sheet, with the year only when it is not this one', () => {
    const entry = series({ nextExpected: '2027-01-05' as IsoDate })
    const listed = firstActive(entry, '2026-12-08' as IsoDate)

    expect(listed?.timing).toBe('next in 28 days, 5 Jan 2027')
    expect(seriesDetailOf(entry, '2026-12-08' as IsoDate).timing).toBe(listed?.timing)
  })

  it('says when an ended series was last paid', () => {
    expect(grouped('ended', series({ standing: 'ended', timing: 'ended', origin: 'user' }), '2026-12-08' as IsoDate)?.timing).toBe('Ended · last paid 5 Nov')
  })

  it('states a fixed price as the amount each time and a varying one as varying', () => {
    expect(firstActive(series({}))?.priceTerms).toBe('€8.40 each time')
    expect(firstActive(series({ pricing: 'varying' }))?.priceTerms).toBe('amount varies')
  })
})

function bills(currency: string, total: string, shortfalls: UpcomingBills['shortfalls'] = []): UpcomingBills {
  return { currency, total: total as DecimalString, count: 2, windowDays: 14, shortfalls, omittedShortfalls: 0 }
}

describe('recurring upcoming bills', () => {
  it('says what is due in the window for each currency', () => {
    const view = toUpcomingBills({ currencies: [bills('EUR', '120.50'), bills('GBP', '9')], omittedCurrencies: 0 })

    expect(view?.due).toEqual([
      { key: 'EUR', text: '€120.50 due in the next 14 days' },
      { key: 'GBP', text: '£9.00 due in the next 14 days' },
    ])
    expect(view?.shortfalls).toEqual([])
  })

  it('warns when an account may not cover what is due from it', () => {
    const shortfall = { accountId: 'account-1' as Uuid, accountName: 'Checking', balance: '12.00' as DecimalString, due: '16.50' as DecimalString }

    const view = toUpcomingBills({ currencies: [bills('EUR', '16.50', [shortfall])], omittedCurrencies: 0 })

    expect(view?.shortfalls).toEqual([{ key: 'account-1-EUR', text: 'Checking may not cover €16.50 due (balance €12.00)' }])
  })

  it('shows nothing when no bill is due', () => {
    expect(toUpcomingBills({ currencies: [], omittedCurrencies: 0 })).toBeNull()
  })

  it('says so when the server could not list every currency or every account short of money', () => {
    const view = toUpcomingBills({ currencies: [{ ...bills('EUR', '16.50'), omittedShortfalls: 2 }], omittedCurrencies: 3 })

    expect(view?.notices).toEqual([
      { key: 'omitted-EUR', text: '2 more accounts may not cover bills due in EUR' },
      { key: 'omitted-currencies', text: 'Bills in 3 more currencies are not shown' },
    ])
  })
})

const changed = (from: string, to: string, changedOn: string, overrides: Partial<RecurringSeries> = {}) =>
  series({ amount: to as DecimalString, priceChange: { from: from as DecimalString, changedOn: changedOn as IsoDate }, ...overrides })

describe('recurring price change on a list row', () => {
  const today = '2026-12-08' as IsoDate

  it('says what the price was, is now, and since when, with an upward tone for an increase', () => {
    expect(firstActive(changed('12.990', '15.990', '2026-12-03', { priceChangeRecent: true }), today)?.priceChange).toEqual({ text: 'Was €12.99 · now €15.99 since 3 Dec', tone: 'up' })
  })

  it('uses a downward tone for a decrease', () => {
    expect(firstActive(changed('15.990', '12.990', '2026-12-03', { priceChangeRecent: true }), today)?.priceChange).toMatchObject({ tone: 'down' })
  })

  it('mentions a change only while the server calls it recent', () => {
    expect(firstActive(changed('12.990', '15.990', '2026-09-08', { priceChangeRecent: true }), today)?.priceChange).not.toBeNull()
    expect(firstActive(changed('12.990', '15.990', '2026-12-03', { priceChangeRecent: false }), today)?.priceChange).toBeNull()
  })

  it('shows nothing for a series that never changed price', () => {
    expect(firstActive(series({}), today)?.priceChange).toBeNull()
  })
})

describe('recurring page from the server view', () => {
  const today = '2026-12-08' as IsoDate
  const rent = series({ id: 'rent' as Uuid, name: 'Rent' })
  const gym = series({ id: 'gym' as Uuid, name: 'Gym', timing: 'paid' })

  it('titles each server group with the month and quiets what is already paid or ended', () => {
    const page = pageOf(serverView({ groups: [{ kind: 'to_pay', series: [rent] }, { kind: 'paid', series: [gym] }, { kind: 'later', series: [] }, { kind: 'maybe', series: [] }, { kind: 'ended', series: [] }] }), today)

    expect(page?.groups.map((group) => [group.title, group.paid])).toEqual([
      ['Still to pay in December', false],
      ['Paid in December', true],
      ['Later', false],
      ['Maybe', false],
      ['Ended', true],
    ])
    expect(page?.groups[1]?.entries.map((entry) => entry.name)).toEqual(['Gym'])
  })

  it('labels the server totals of the month without adding anything up', () => {
    const page = pageOf(
      serverView({
        summary: [
          total('to_pay', [{ currency: 'EUR', amount: '820' as DecimalString }]),
          total('paid', [{ currency: 'EUR', amount: '30' as DecimalString }, { currency: 'USD', amount: '5' as DecimalString }]),
          total('month', [{ currency: 'EUR', amount: '850' as DecimalString }, { currency: 'USD', amount: '5' as DecimalString }]),
        ],
      }),
      today,
    )

    expect(page?.summary.map((line) => [line.label, line.muted, line.totals])).toEqual([
      ['Still to pay in December', false, [{ currency: 'EUR', amount: '820' }]],
      ['Paid so far', true, [{ currency: 'EUR', amount: '30' }, { currency: 'USD', amount: '5' }]],
      ['December in total', true, [{ currency: 'EUR', amount: '850' }, { currency: 'USD', amount: '5' }]],
    ])
  })

  it('shows the maybe total when the server sends the maybe view', () => {
    const page = pageOf(serverView({ groups: [{ kind: 'maybe', series: [rent] }], summary: [total('maybe', [{ currency: 'EUR', amount: '8.4' as DecimalString }])] }), today)

    expect(page?.summary).toEqual([{ kind: 'maybe', label: 'Maybe', muted: false, totals: [{ currency: 'EUR', amount: '8.4' }], omitted: null }])
  })

  it('says so when a total of the month has more currencies than the server lists', () => {
    const page = pageOf(serverView({ summary: [total('month', [{ currency: 'EUR', amount: '850' as DecimalString }], 2)] }), today)

    expect(page?.summary[0]?.omitted).toBe('and 2 more currencies not shown')
  })

  it('files each loaded entry under its server group and lists hidden ones apart, counting every hidden one', () => {
    const hidden = series({ id: 'old' as Uuid, name: 'Old gym', status: 'dismissed' })
    const page = pageOf(serverView({ groups: [{ kind: 'to_pay', series: [rent] }, { kind: 'hidden', series: [hidden] }], hidden: 4 }), today)

    expect(page?.groups.map((group) => group.kind)).toEqual(['to_pay'])
    expect(page?.hidden).toEqual([{ id: 'old', name: 'Old gym' }])
    expect(page?.hiddenCount).toBe(4)
  })

  it('has nothing to show when nothing repeats', () => {
    expect(pageOf(serverView({ empty: true }), today)).toBeNull()
  })
})
