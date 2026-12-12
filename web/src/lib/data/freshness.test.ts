import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { pagedQuerySpecs, querySpecs } from './catalog'
import { refreshDelayOf } from './freshness'

const now = new Date(2026, 11, 9, 22, 30).getTime()

describe('refreshDelayOf', () => {
  it('keeps an answer without an expiry until something it depends on changes', () => {
    expect(refreshDelayOf({ fetchedAt: now, expiresAt: null }, undefined, now)).toBe(false)
  })

  it('refreshes at the moment the answer expires', () => {
    expect(refreshDelayOf({ fetchedAt: now, expiresAt: now + 60_000 }, undefined, now)).toBe(60_000)
  })

  it('refreshes soon, not in a tight loop, when the expiry has already passed', () => {
    expect(refreshDelayOf({ fetchedAt: now, expiresAt: now - 5_000 }, undefined, now)).toBe(1_000)
  })

  it('refreshes soon when the data it was derived from changed after it was fetched', () => {
    expect(refreshDelayOf({ fetchedAt: now, expiresAt: null }, now + 10, now + 20)).toBe(1_000)
  })

  it('ignores a dependency change the answer already reflects', () => {
    expect(refreshDelayOf({ fetchedAt: now, expiresAt: null }, now - 10, now)).toBe(false)
  })
})

describe('views that depend on the viewer day', () => {
  const zone = process.env.TZ
  const dayViews = {
    upcomingBills: querySpecs.upcomingBills.expiresAt,
    recurringView: querySpecs.recurringView.expiresAt,
    recurringEntries: pagedQuerySpecs.recurringEntries.expiresAt,
    payeeSummary: querySpecs.payeeSummary.expiresAt,
    monthlyHistory: querySpecs.monthlyHistory.expiresAt,
    holdings: querySpecs.holdings.expiresAt,
    recurringSeriesById: querySpecs.recurringSeriesById.expiresAt,
    recurringSeriesOfEvent: querySpecs.recurringSeriesOfEvent.expiresAt,
    attention: pagedQuerySpecs.attention.expiresAt,
    payeeSeries: pagedQuerySpecs.payeeSeries.expiresAt,
  }

  beforeAll(() => {
    process.env.TZ = 'Pacific/Auckland'
  })

  afterAll(() => {
    process.env.TZ = zone
  })

  it.each(Object.entries(dayViews))('%s expires at the next local midnight, not the UTC one', (_, expiresAt) => {
    const fetchedAt = new Date(2026, 11, 9, 22, 30).getTime()
    expect(new Date(fetchedAt).getUTCDate()).toBe(9)
    expect(expiresAt?.(undefined as never, fetchedAt)).toBe(new Date(2026, 11, 10).getTime())
  })

  it.each(Object.entries(dayViews))('%s loaded at 23:59 local refetches a minute later, after midnight', (_, expiresAt) => {
    const fetchedAt = new Date(2026, 11, 9, 23, 59).getTime()
    const expiry = expiresAt?.(undefined as never, fetchedAt) ?? null
    expect(refreshDelayOf({ fetchedAt, expiresAt: expiry }, undefined, fetchedAt)).toBe(60_000)
    expect(new Date(fetchedAt + 60_000).getDate()).toBe(10)
  })
})

describe('views that show bank access', () => {
  const sessionChangingAt = (...bankStateChanges: string[]) => ({ session: { bankState: 'active', bankValidUntil: '2027-03-01T00:00:00Z', bankStateChanges } }) as never

  it('the accounts list refreshes when the first bank access turns expiring or expired', () => {
    const held = [sessionChangingAt('2027-02-26T00:00:00Z', '2027-03-01T00:00:00Z'), sessionChangingAt(), sessionChangingAt('2027-01-10T08:00:00Z')]
    expect(pagedQuerySpecs.bankAccounts.expiresAt?.(held, now)).toBe(Date.parse('2027-01-10T08:00:00Z'))
  })

  it('the accounts list has no time-based expiry when no bank access will change by itself', () => {
    expect(pagedQuerySpecs.bankAccounts.expiresAt?.([sessionChangingAt()], now)).toBeNull()
  })

  it('one held account refreshes when its bank access changes', () => {
    expect(querySpecs.heldAccount.expiresAt?.(sessionChangingAt('2027-02-26T00:00:00Z', '2027-03-01T00:00:00Z'), now)).toBe(Date.parse('2027-02-26T00:00:00Z'))
    expect(querySpecs.heldAccount.expiresAt?.(null, now)).toBeNull()
  })
})
