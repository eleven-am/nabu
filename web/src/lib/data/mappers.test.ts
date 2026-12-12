import { describe, expect, it } from 'vitest'
import type { DecimalString, HeldAccount, IsoDate, Uuid } from '@/lib/contract/types'
import { pagedQuerySpecs, querySpecs } from './catalog'
import { canonicalDecimal, feedVariablesOf, monthlyHistoryOf } from './mappers'
import { DataError } from './operations'

const uuid = (value: string) => value as Uuid
const decimal = (value: string) => value as DecimalString
const date = (value: string) => value as IsoDate

function mapQuery(name: keyof typeof querySpecs, variables: unknown, raw: unknown) {
  const spec = querySpecs[name]
  return (spec.plan as (variables: unknown) => { map: (raw: unknown) => unknown })(variables).map(raw)
}

function mapPage(name: keyof typeof pagedQuerySpecs, variables: unknown, raw: unknown) {
  const spec = pagedQuerySpecs[name]
  return (spec.plan as (variables: unknown) => { map: (raw: unknown) => unknown[] })(variables).map(raw)
}

describe('transaction feed mapping', () => {
  const row = {
    id: uuid('e1'),
    kind: 'purchase',
    moveKind: 'none',
    date: date('2026-12-01'),
    amount: decimal('12.340'),
    currency: 'EUR',
    direction: 'DBIT',
    accountID: uuid('a1'),
    accountName: 'Main · 1234',
    faceRecordID: uuid('r1'),
    counterAccountID: null,
    counterAccount: null,
    counterLabel: '',
    counterAmount: null,
    counterCurrency: null,
    payeeKey: 'lidl',
    payeeName: 'Lidl',
    categoryReason: 'cardCategory',
    groupedBy: 'cardCopy',
    doubt: 'none',
    status: 'pending',
    category: { id: uuid('c1'), name: 'Groceries', color: 'olive', builtinKey: 'groceries' },
    logo: { url: '/v1/logo/lidl.de', website: 'lidl.de' },
    payeeMerge: { payeeKey: 'lidlfrance', name: 'Lidl France', source: 'website' },
    description: 'LIDL',
    _count: { records: 3 },
  }

  function mapped(items: unknown[]) {
    return pagedQuerySpecs.transactions.plan({ filter: {}, take: 60 }).map({ transactionFeed: { items } } as never)
  }

  it('turns wire directions into the credit and debit the views use', () => {
    const [debit, credit] = mapped([row, { ...row, id: uuid('e2'), direction: 'CRDT' }])
    expect([debit?.direction, credit?.direction]).toEqual(['debit', 'credit'])
  })

  it('keeps amounts as exact decimal strings', () => {
    expect(mapped([row])[0]?.amount).toBe('12.340')
  })

  it('carries the server account names, the count of every line, the merge and the pending status', () => {
    const [event] = mapped([row])
    expect([event?.accountName, event?.counterAccountName]).toEqual(['Main · 1234', null])
    const [move] = mapped([{ ...row, counterAccountID: uuid('a2'), counterAccount: { name: 'Savings' } }])
    expect(move?.counterAccountName).toBe('Savings')
    expect(event?.lineCount).toBe(3)
    expect(event?.payeeMerge).toEqual({ payeeKey: 'lidlfrance', name: 'Lidl France', source: 'website' })
    expect(event?.description).toBe('LIDL')
    expect(event?.pending).toBe(true)
    expect(event?.groupedBy).toBe('cardCopy')
  })

  it('refuses a category without an identity instead of inventing one', () => {
    expect(() => mapped([{ ...row, category: { id: null, name: 'Groceries', color: 'olive', builtinKey: null } }])).toThrow(DataError)
  })

  it('maps every bank line of a page with the name the server gives its account', () => {
    const lines = mapPage('eventRecords', { eventId: uuid('e1') }, {
      eventRecords: {
        items: [
          { id: uuid('r1'), accountID: uuid('a2'), accountName: 'Savings · 9876', effectiveDate: date('2026-12-01'), amount: decimal('12.340'), currency: 'EUR', direction: 'DBIT', remittanceInformation: 'LIDL' },
          { id: uuid('r2'), accountID: uuid('a1'), accountName: 'Main · 1234', effectiveDate: date('2026-12-02'), amount: decimal('12.340'), currency: 'EUR', direction: 'CRDT', remittanceInformation: null },
        ],
      },
    })
    expect(lines).toEqual([
      { id: 'r1', accountID: 'a2', accountName: 'Savings · 9876', date: '2026-12-01', amount: '12.340', currency: 'EUR', direction: 'debit', text: 'LIDL' },
      { id: 'r2', accountID: 'a1', accountName: 'Main · 1234', date: '2026-12-02', amount: '12.340', currency: 'EUR', direction: 'credit', text: '' },
    ])
  })

  it('refuses an event whose kind, reason or grouping is missing', () => {
    for (const field of ['kind', 'categoryReason', 'groupedBy', 'doubt']) expect(() => mapped([{ ...row, [field]: null }]), field).toThrow(DataError)
  })
})

describe('flow group mapping', () => {
  const variables = { by: 'bookingDate', currency: 'EUR', from: date('2026-12-01'), to: date('2026-12-05') } as const

  it('reads the flow totals of the bucket live', () => {
    expect(querySpecs.transactionGroups.transport).toBe('live')
  })

  it('buckets each server total by its bucket', () => {
    const groups = mapQuery('transactionGroups', variables, { flowTotals: [{ bucket: date('2026-12-02'), direction: 'CRDT', total: decimal('5.000') }] })
    expect(groups).toEqual([{ key: { bucket: '2026-12-02', direction: 'credit' }, sum: { amount: '5.000' } }])
  })

  it('maps the direction totals without a bucket', () => {
    const totals = mapQuery('transactionGroups', { ...variables, by: null }, { flowTotals: [{ bucket: null, direction: 'DBIT', total: decimal('9.000') }] })
    expect(totals).toEqual([{ key: { bucket: null, direction: 'debit' }, sum: { amount: '9.000' } }])
  })
})

describe('account mapping', () => {
  const session = { id: uuid('s1'), aspspName: 'Nordea', aspspCountry: 'FI', state: 'revoked', isCurrent: true, currentSessionId: uuid('s1'), validUntil: null, createdAt: null, bankState: 'active', bankValidUntil: '2027-03-01T00:00:00Z', bankStateChanges: [] }
  const account = { id: uuid('a1'), bankSessionID: uuid('s1'), iban: 'FI00', displayName: 'Main', ibanTail: '', currency: 'EUR', accountType: 'CACC', balanceIsFiller: false }
  const held = (history: { asOf: string; amount: string }[]) =>
    mapPage('bankAccounts', undefined, {
      accounts: [{ ...account, bankSession: session, balanceTrace: history.map((entry) => ({ asOf: date(entry.asOf), amount: decimal(entry.amount) })) }],
    }) as HeldAccount[]

  it('carries the connection state and the current connection of its bank as the server gives them', () => {
    expect(held([])[0]?.session).toMatchObject({ state: 'revoked', isCurrent: true, currentSessionId: uuid('s1'), bankState: 'active', bankValidUntil: '2027-03-01T00:00:00Z', bankStateChanges: [] })
  })

  it('takes the newest balance of the history as the current balance', () => {
    const [entry] = held([{ asOf: '2026-12-01', amount: '10.000' }, { asOf: '2026-12-02', amount: '12.500' }])
    expect(entry?.account.currentBalance?.amount).toBe('12.500')
    expect(entry?.account.balanceHistory.map((point) => point.amount)).toEqual(['10.000', '12.500'])
  })

  it('leaves the current balance unavailable when there is no history', () => {
    expect(held([])[0]?.account.currentBalance).toBeNull()
  })

  it('offers every account by the name the server gives it', () => {
    expect(mapPage('accountOptions', undefined, { accounts: [{ id: uuid('a1'), displayName: 'Main · 1234' }] })).toEqual([{ id: 'a1', name: 'Main · 1234' }])
  })
})

describe('admin list mapping', () => {
  it('lists an invite by the address it was sent to', () => {
    const [invite] = mapPage('invites', undefined, { openInvites: { items: [{ id: uuid('i1'), email: 'a@b.c', createdAt: null, expiresAt: null, usedAt: null, revokedAt: null }] } }) as { email: string }[]
    expect(invite?.email).toBe('a@b.c')
  })

  it('maps recurring series with no category to an explicit null', () => {
    const [series] = mapPage('payeeSeries', { payeeKey: 'netflix' }, {
      recurringList: {
        items: [
        {
          id: uuid('r1'),
          payeeKey: 'netflix',
          name: 'Netflix International B.V.',
          currency: 'EUR',
          amount: decimal('9.990'),
          frequency: 'monthly',
          pricing: 'fixed',
          standing: 'due',
          timing: 'upcoming',
          status: 'active',
          origin: 'detected',
          lastSeen: date('2026-11-20'),
          occurrences: 5,
          previousAmount: null,
          priceChangedOn: null,
          priceChangeRecent: false,
          nextExpected: date('2026-12-20'),
          category: null,
          logo: null,
        },
        ],
      },
    }) as { category: unknown; name: string; priceChange: unknown; pricing: unknown; standing: unknown }[]
    expect(series?.category).toBeNull()
    expect(series?.pricing).toBe('fixed')
    expect(series?.standing).toBe('due')
    expect(series?.name).toBe('Netflix International B.V.')
    expect(series?.priceChange).toBeNull()
  })

  it('maps a recurring price change to the previous amount and the day it began', () => {
    const [series] = mapPage('payeeSeries', { payeeKey: 'netflix' }, {
      recurringList: {
        items: [
        {
          id: uuid('r2'),
          payeeKey: 'netflix',
          name: 'Netflix',
          currency: 'EUR',
          amount: decimal('15.990'),
          frequency: 'monthly',
          pricing: 'fixed',
          standing: 'due',
          timing: 'upcoming',
          status: 'active',
          origin: 'detected',
          lastSeen: date('2026-12-03'),
          occurrences: 5,
          previousAmount: decimal('12.990'),
          priceChangedOn: date('2026-12-03'),
          priceChangeRecent: true,
          nextExpected: date('2027-01-03'),
          category: null,
          logo: null,
        },
        ],
      },
    }) as { priceChange: unknown }[]
    expect(series?.priceChange).toEqual({ from: '12.990', changedOn: '2026-12-03' })
  })

  it('maps alerts of both kinds', () => {
    const alerts = mapPage('alerts', undefined, {
      alerts: {
        items: [
          { id: uuid('a1'), kind: 'price_increase', inviteEmail: null, name: 'Netflix', currency: 'EUR', fromAmount: decimal('12.990'), toAmount: decimal('15.990'), changedOn: date('2026-12-03'), readAt: null, logo: null },
          { id: uuid('a2'), kind: 'invite_locked', inviteEmail: 'guest@example.test', name: '', currency: null, fromAmount: null, toAmount: null, changedOn: date('2026-12-04'), readAt: '2026-12-05T10:00:00Z', logo: null },
        ],
      },
    })
    expect(alerts).toEqual([
      { kind: 'price_increase', id: 'a1', name: 'Netflix', currency: 'EUR', from: '12.990', to: '15.990', changedOn: '2026-12-03', unread: true, logoUrl: null },
      { kind: 'invite_locked', id: 'a2', email: 'guest@example.test', unread: false },
    ])
  })

  it('maps monthly history directions for the monthly view', () => {
    const [month] = monthlyHistoryOf({ monthlyHistory: [{ year: 2026, month: 11, entries: [{ currency: 'EUR', direction: 'CRDT', total: decimal('1.000'), count: 1 }] }] } as never)
    expect(month?.entries[0]?.direction).toBe('credit')
  })
})

describe('transaction feed variables', () => {
  it('passes each filter to the server as a typed argument and leaves the policy to the server', () => {
    expect(feedVariablesOf({ accountID: uuid('a1'), direction: 'credit', from: date('2026-12-01'), to: date('2026-12-31'), min: decimal('1'), max: decimal('20'), text: ' lidl ', category: 'none' }, 60)).toEqual({
      account: uuid('a1'),
      direction: 'CRDT',
      from: '2026-12-01',
      to: '2026-12-31',
      min: '1',
      max: '20',
      text: ' lidl ',
      category: 'none',
      viewedFrom: uuid('a1'),
      take: 60,
    })
  })

  it('signs one event from the account the page views without filtering the read to it', () => {
    expect(feedVariablesOf({ event: uuid('e1') }, 1, uuid('a1'))).toMatchObject({ account: undefined, event: uuid('e1'), viewedFrom: uuid('a1') })
  })

  it('sends nothing for filters that are not set', () => {
    expect(feedVariablesOf({}, 60)).toEqual({ account: undefined, direction: undefined, from: undefined, to: undefined, min: undefined, max: undefined, text: undefined, category: undefined, take: 60 })
  })

  it('sends amounts in the canonical form the server accepts', () => {
    expect(canonicalDecimal('5.00')).toBe('5')
    expect(canonicalDecimal('5.50')).toBe('5.5')
    expect(canonicalDecimal('007.250')).toBe('7.25')
    expect(canonicalDecimal('0.0')).toBe('0')
    expect(canonicalDecimal('100')).toBe('100')
    expect(feedVariablesOf({ min: decimal('1.50'), max: decimal('20.000') }, 60)).toMatchObject({ min: '1.5', max: '20' })
  })
})

describe('bank countries mapping', () => {
  it('names each country and sorts by name', () => {
    expect(mapQuery('bankCountries', undefined, { bankCountries: [{ code: 'SE' }, { code: 'DE' }, { code: 'FR' }] })).toEqual([
      { code: 'FR', name: 'France' },
      { code: 'DE', name: 'Germany' },
      { code: 'SE', name: 'Sweden' },
    ])
  })
})

describe('balance trend mapping', () => {
  it('keeps each currency series with its dated totals', () => {
    const trends = mapQuery('balanceTrend', { from: '2026-12-01' as IsoDate, to: '2026-12-02' as IsoDate, step: 'day' }, { balanceTrend: [{ currency: 'EUR', points: [{ date: '2026-12-01', total: '100' }, { date: '2026-12-02', total: '110.5' }] }] })

    expect(trends).toEqual([{ currency: 'EUR', points: [{ date: '2026-12-01', total: '100' }, { date: '2026-12-02', total: '110.5' }] }])
  })
})

describe('payee review mapping', () => {
  it('keeps the server order of the uncategorised payees', () => {
    const payees = [
      { payeeKey: 'large', name: 'Large', paymentCount: 1, lastBookedOn: date('2026-12-04'), totals: [{ currency: 'EUR', total: decimal('50.000'), count: 1 }], logo: null },
      { payeeKey: 'small', name: 'Small', paymentCount: 1, lastBookedOn: date('2026-12-03'), totals: [{ currency: 'EUR', total: decimal('5.000'), count: 1 }], logo: { url: '/logos/small.png' } },
    ]
    const mapped = mapPage('uncategorisedPayees', undefined, { uncategorisedPayees: { items: payees } }) as { payeeKey: string }[]
    expect(mapped.map((payee) => payee.payeeKey)).toEqual(['large', 'small'])
  })

  it('maps the current category of a similar payee, or none', () => {
    const category = { id: uuid('c1'), name: 'Pets', color: 'sand', builtinKey: null }
    const similar = [
      { payeeKey: 'ps5521', name: 'PS5521', paymentCount: 2, logo: null, category },
      { payeeKey: 'ps7788', name: 'PS7788', paymentCount: 1, logo: null, category: null },
    ]
    const mapped = mapPage('similarPayees', { payeeKey: 'petshop' }, { similarPayees: { items: similar } }) as { category: unknown }[]
    expect(mapped[0]?.category).toEqual({ id: 'c1', name: 'Pets', color: 'sand', builtinKey: null })
    expect(mapped[1]?.category).toBeNull()
  })
})

describe('payee summary mapping', () => {
  const served = {
    currencies: [{ currency: 'EUR', count: 4, paid: decimal('50.000'), received: decimal('3000.000'), paidThisYear: decimal('25.000'), receivedThisYear: decimal('0') }],
    chartMonths: [date('2026-01-01'), date('2026-12-01')],
    months: [{ month: date('2026-11-01'), currency: 'EUR', paid: decimal('25.000'), received: decimal('3000.000') }],
    span: { count: 4, first: date('2025-06-10'), last: date('2026-11-28') },
  }

  it('takes the totals, chart window and span the server derived from the viewer day', () => {
    expect(mapQuery('payeeSummary', { payeeKey: 'sncf' }, { payeeSummary: served })).toEqual(served)
    expect(mapQuery('payeeSummary', { payeeKey: 'me' }, { payeeSummary: { ...served, currencies: [], months: [], span: null } })).toMatchObject({ span: null })
  })

  it('maps the payee profile the server settled on, with an explicit null category and the server stats', () => {
    const flow = { leading: 'received', paidAny: true, receivedAny: true }
    const profile = mapQuery('payeeProfile', { payeeKey: 'sncf' }, { payeeProfile: { aliases: [{ payeeKey: 'sncfvoyages', name: 'SNCF Voyages', source: 'user' }], ownAccount: false, category: null, flow } })

    expect(profile).toEqual({ aliases: [{ payeeKey: 'sncfvoyages', name: 'SNCF Voyages', source: 'user' }], ownAccount: false, category: null, stats: flow })
  })

  it('asks the server for the payee alone, leaving the year and chart window to the viewer day', () => {
    expect(querySpecs.payeeSummary.plan({ payeeKey: 'sncf' }).variables).toEqual({ payeeKey: 'sncf' })
  })
})
