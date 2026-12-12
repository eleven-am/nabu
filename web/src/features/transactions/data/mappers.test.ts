import { describe, expect, it } from 'vitest'
import type { DecimalString, IsoDate, Uuid } from '@/lib/contract/types'
import { bankLine, ledgerEvent, savingsAccount } from './events.fixture'
import { bankLineOf, groupByMonth, toRow } from './mappers'

const move = ledgerEvent({ kind: 'move', moveKind: 'transfer', shownDirection: null, payeeKey: '', payeeName: 'Leo Morel', counterAccountID: savingsAccount, counterAccountName: 'Savings', groupedBy: 'mirroredMove', lineCount: 2 })

describe('event rows', () => {
  it('shows the payee name the server chose without inventing another', () => {
    expect(toRow(ledgerEvent({ payeeName: 'Example Merchant' })).name).toBe('Example Merchant')
    expect(toRow(ledgerEvent({ payeeName: '' })).name).toBe('')
  })

  it('shows a move once, unsigned, from the paying account to the receiving one', () => {
    const row = toRow(move)

    expect(row.name).toBe('Main → Savings')
    expect(row.detail).toBe('Transfer')
    expect(row.shownDirection).toBeNull()
    expect(row.why).toBe('Move between your accounts — both sides found')
  })

  it('titles a transfer by the display names the server gives its accounts', () => {
    expect(toRow({ ...move, accountName: 'Boursorama Banque', counterAccountName: 'Revolut' }).name).toBe('Boursorama Banque → Revolut')
  })

  it('notes the display name of the account the server gives', () => {
    expect(toRow(ledgerEvent({ kind: 'refund', direction: 'credit', accountName: 'Boursorama Banque' })).detail).toBe('Refund · Boursorama Banque')
  })

  it('signs a move with the direction the server gives for the viewed account', () => {
    expect(toRow({ ...move, shownDirection: 'credit' }).shownDirection).toBe('credit')
    expect(toRow({ ...move, shownDirection: 'debit' }).shownDirection).toBe('debit')
  })

  it('names an unconnected other side by its label and an unknown one plainly', () => {
    expect(toRow(ledgerEvent({ kind: 'move', moveKind: 'topUp', counterAccountID: null, counterLabel: 'Holiday Fund' })).name).toBe('Main → Holiday Fund')
    expect(toRow(ledgerEvent({ kind: 'move', moveKind: 'transfer', counterAccountID: null })).name).toBe('Main → Unknown account')
  })

  it.each([
    ['transfer', 'Transfer'],
    ['cardBill', 'Card bill'],
    ['exchange', 'Exchange'],
    ['topUp', 'Top-up'],
    ['returnedDebit', 'Returned direct debit'],
  ] as const)('names a %s move in the detail', (moveKind, note) => {
    expect(toRow(ledgerEvent({ kind: 'move', moveKind, counterAccountID: savingsAccount, counterAccountName: 'Savings' })).detail).toBe(note)
  })

  it('shows what a currency exchange became', () => {
    const row = toRow(ledgerEvent({ kind: 'move', moveKind: 'exchange', counterAccountID: savingsAccount, counterAccountName: 'Savings', counterAmount: '5594' as DecimalString, counterCurrency: 'EUR' }))

    expect(row.detail).toBe('Exchange · became €5,594.00')
  })

  it('marks a refund, a pending event and an event that needs a look in the detail', () => {
    expect(toRow(ledgerEvent({ kind: 'refund', direction: 'credit' })).detail).toBe('Refund · Main')
    expect(toRow(ledgerEvent({ pending: true })).detail).toBe('Main · Pending')
    const doubtful = toRow(ledgerEvent({ doubt: 'possibleMove' }))
    expect(doubtful.detail).toBe('Main · Needs a look')
    expect(doubtful.doubtNote).toContain('counts in no total until you decide')
  })

  it('counts every bank line of the event and says why they belong together', () => {
    const row = toRow(ledgerEvent({ groupedBy: 'cardCopy', lineCount: 3 }))

    expect(row.lineCount).toBe(3)
    expect(row.why).toBe('The card line and the account line are the same purchase')
  })

  it('shows a bank line by the account name the server gives it, and says when the bank sent no text', () => {
    const line = bankLineOf(bankLine({ id: '00000000-0000-0000-0000-0000000000f2' as Uuid, accountID: savingsAccount, accountName: 'Savings · 9876', text: '' }))

    expect([line.account, line.text]).toEqual(['Savings · 9876', 'No text from the bank'])
  })

  it('carries a payee merge and why the category was chosen', () => {
    const row = toRow(ledgerEvent({ payeeMerge: { payeeKey: 'anthropicireland', name: 'Anthropic Ireland', source: 'website' }, categoryReason: 'cardCategory' }))

    expect(row.payeeMerge).toEqual({ payeeKey: 'anthropicireland', name: 'Anthropic Ireland', source: 'website' })
    expect(row.categoryReason).toBe('cardCategory')
  })

  it('has no payee key for a move', () => {
    expect(toRow(move).payeeKey).toBeNull()
  })
})

describe('grouping by month and day', () => {
  it('keeps one row per event under its date', () => {
    const months = groupByMonth({ events: [ledgerEvent(), ledgerEvent({ id: '2' as Uuid }), ledgerEvent({ id: '3' as Uuid, date: '2026-11-30' as IsoDate })], today: '2026-12-10' as IsoDate, totals: null })

    expect(months.flatMap((month) => month.days.map((day) => [day.date, day.rows.length]))).toEqual([['2026-12-01', 2], ['2026-11-30', 1]])
  })

  it('starts a month, named with its year, exactly where the month changes', () => {
    const dates = ['2026-12-02', '2026-12-01', '2026-11-30', '2026-11-03', '2025-12-31']
    const events = dates.map((date, index) => ledgerEvent({ id: String(index) as Uuid, date: date as IsoDate }))

    const months = groupByMonth({ events, today: '2026-12-10' as IsoDate, totals: null })

    expect(months.map((month) => [month.heading, month.days.map((day) => day.date)])).toEqual([
      ['December 2026', ['2026-12-02', '2026-12-01']],
      ['November 2026', ['2026-11-30', '2026-11-03']],
      ['December 2025', ['2025-12-31']],
    ])
  })

  it('shows the server totals of each month, per currency, not a sum of the loaded rows', () => {
    const events = [ledgerEvent({ date: '2026-12-01' as IsoDate }), ledgerEvent({ id: '2' as Uuid, date: '2026-11-30' as IsoDate })]
    const totals = [
      { month: '2026-12-01' as IsoDate, currency: 'EUR', spent: '500.00' as DecimalString, received: '20.00' as DecimalString },
      { month: '2026-12-01' as IsoDate, currency: 'GBP', spent: '7.50' as DecimalString, received: '0' as DecimalString },
    ]

    const months = groupByMonth({ events, today: '2026-12-10' as IsoDate, totals })

    expect(months.map((month) => month.totals?.map((line) => line.text))).toEqual([['spent €500.00 · received €20.00', 'spent £7.50 · received £0.00'], []])
  })

  it('shows only the side the server returns for a direction filter', () => {
    const totals = [
      { month: '2026-12-01' as IsoDate, currency: 'EUR', spent: null, received: '20.00' as DecimalString },
      { month: '2026-11-01' as IsoDate, currency: 'EUR', spent: '9.99' as DecimalString, received: null },
    ]
    const events = [ledgerEvent({ date: '2026-12-01' as IsoDate }), ledgerEvent({ id: '2' as Uuid, date: '2026-11-30' as IsoDate })]

    const months = groupByMonth({ events, today: '2026-12-10' as IsoDate, totals })

    expect(months.map((month) => month.totals?.map((line) => line.text))).toEqual([['received €20.00'], ['spent €9.99']])
  })

  it('leaves the totals out while the server has not answered', () => {
    const [month] = groupByMonth({ events: [ledgerEvent()], today: '2026-12-10' as IsoDate, totals: null })

    expect(month?.totals).toBeNull()
  })
})
