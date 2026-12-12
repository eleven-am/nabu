import { describe, expect, it } from 'vitest'
import type { IsoDate, Uuid } from '@/lib/contract/types'
import { endLabelOf, filterChipsOf, filterOf, statementPeriodOf } from './search'

const accounts = [{ id: 'acc-1', label: 'M MOREL LEO · Boursorama Banque' }]
const categories = [{ id: 'cat-1' as Uuid, name: 'Travel', color: 'var(--color-cat-olive)', current: false }]

describe('filterChipsOf', () => {
  it('shows nothing when no filter is set, even with a search text', () => {
    expect(filterChipsOf({ q: 'lidl' }, accounts, categories, null)).toEqual([])
  })

  it('names a period, a direction, an account, a category and an amount range', () => {
    const chips = filterChipsOf({ from: '2026-12-01', to: '2026-12-31', direction: 'debit', account: 'acc-1', category: 'cat-1', min: '10', max: '50' }, accounts, categories, null)
    expect(chips).toEqual([
      { label: '1 Dec 2026 – 31 Dec 2026', clears: ['from', 'to'] },
      { label: 'Money out', clears: ['direction'] },
      { label: 'M MOREL LEO · Boursorama Banque', clears: ['account'] },
      { label: 'Travel', clears: ['category'] },
      { label: 'Amount 10 – 50', clears: ['min', 'max'] },
    ])
  })

  it('handles open-ended periods and amounts and the uncategorised filter', () => {
    expect(filterChipsOf({ from: '2026-12-01', min: '10', category: 'none' }, accounts, categories, null).map((chip) => chip.label)).toEqual(['From 1 Dec 2026', 'Uncategorised', 'Amount over 10'])
    expect(filterChipsOf({ to: '2026-12-31', max: '50' }, accounts, categories, null).map((chip) => chip.label)).toEqual(['Until 31 Dec 2026', 'Amount under 50'])
  })

  it('says everything matches whenever a filter or a search text narrows the list', () => {
    expect(endLabelOf({}, [])).toBe('That is everything.')
    expect(endLabelOf({ q: 'lidl' }, [])).toBe('That is everything matching these filters.')
    expect(endLabelOf({ min: '5' }, filterChipsOf({ min: '5' }, accounts, categories, null))).toBe('That is everything matching these filters.')
  })
})

describe('filterOf', () => {
  it('hands the search text to the server filter as text', () => {
    expect(filterOf({ q: 'lidl' }).text).toBe('lidl')
  })

  it('hands the payee to the server payee filter, not to the text search', () => {
    expect(filterOf({ payee: 'netflix' })).toMatchObject({ payee: 'netflix', text: undefined })
  })
})

describe('payee chip', () => {
  it('names the payee filter by the payee shown in the list, and clears only it', () => {
    expect(filterChipsOf({ payee: 'netflix' }, accounts, categories, 'Netflix')).toEqual([{ label: 'Netflix', clears: ['payee'] }])
    expect(filterChipsOf({ payee: 'netflix' }, accounts, categories, null)).toEqual([{ label: 'One payee', clears: ['payee'] }])
  })
})

describe('statementPeriodOf', () => {
  const today = '2026-12-12' as IsoDate

  it('uses the filtered period, filling a missing end with today and a missing start with the first of its month', () => {
    expect(statementPeriodOf({ from: '2026-11-03' as IsoDate, to: '2026-11-20' as IsoDate }, today)).toEqual({ from: '2026-11-03', to: '2026-11-20' })
    expect(statementPeriodOf({ from: '2026-10-01' as IsoDate }, today)).toEqual({ from: '2026-10-01', to: '2026-12-12' })
    expect(statementPeriodOf({ to: '2026-11-20' as IsoDate }, today)).toEqual({ from: '2026-11-01', to: '2026-11-20' })
  })

  it('covers this month so far without a period filter', () => {
    expect(statementPeriodOf({ payee: 'edf' }, today)).toEqual({ from: '2026-12-01', to: '2026-12-12' })
  })
})
