import { describe, expect, it } from 'vitest'
import type { AttentionItem, CurrencyHolding, DecimalString, IsoDate, IsoDateTime } from '@/lib/contract/types'
import { toAttention, toHoldingSelection } from './mappers'

function holding(currency: string, total: string, isDefault = false): CurrencyHolding {
  return { currency, total: total as DecimalString, accounts: 1, accountsWithoutBalance: 0, oldestAsOf: null, isDefault }
}

describe('overview holdings', () => {
  it('keeps the server order of the holdings', () => {
    const selection = toHoldingSelection([holding('EUR', '100', true), holding('GBP', '20'), holding('CAD', '0')])

    expect(selection?.currencies).toEqual(['EUR', 'GBP', 'CAD'])
    expect(selection?.others.map((entry) => entry.currency)).toEqual(['GBP', 'CAD'])
  })

  it('makes a valid requested currency active without changing selector order', () => {
    const selection = toHoldingSelection([holding('EUR', '100', true), holding('GBP', '20'), holding('CAD', '0')], 'GBP')

    expect(selection?.active.currency).toBe('GBP')
    expect(selection?.others.map((entry) => entry.currency)).toEqual(['EUR', 'CAD'])
    expect(selection?.currencies).toEqual(['EUR', 'GBP', 'CAD'])
  })

  it('falls back to the holding the server marks as the default for an invalid request', () => {
    const selection = toHoldingSelection([holding('CAD', '0'), holding('EUR', '100', true)], 'JPY')

    expect(selection?.active.currency).toBe('EUR')
  })

  it('shows nothing without holdings', () => {
    expect(toHoldingSelection([])).toBeNull()
  })
})


function balanceGapItem(amount: string, others: number): AttentionItem {
  return {
    kind: 'balance_gap',
    at: '2026-11-14T00:00:00Z' as IsoDateTime,
    bankSession: null,
    account: { id: 'account-1', displayName: 'Revolut GBP', currency: 'GBP' } as AttentionItem['account'],
    syncRun: null,
    gap: { from: '2026-11-14' as IsoDate, amount: amount as DecimalString, currency: 'GBP', others },
  }
}

describe('overview attention balance gap', () => {
  it('says money left an account around a day without a transaction', () => {
    const attention = toAttention([balanceGapItem('-4851.53', 0)])

    expect(attention?.first).toEqual({ text: 'Revolut GBP: £4,851.53 left around 14 Nov without a transaction', to: '/accounts' })
  })

  it('says money arrived when the gap is positive', () => {
    expect(toAttention([balanceGapItem('300.00', 0)])?.first.text).toBe('Revolut GBP: £300.00 arrived around 14 Nov without a transaction')
  })

  it('mentions earlier gaps of the same account', () => {
    expect(toAttention([balanceGapItem('-20.00', 2)])?.first.text).toMatch(/without a transaction and 2 more$/)
  })

  it('skips a balance gap the server sent without its gap', () => {
    const malformed = { ...balanceGapItem('-20.00', 0), gap: null }

    expect(toAttention([malformed])).toBeNull()
    expect(toAttention([malformed, balanceGapItem('-20.00', 0)])).toMatchObject({ more: 0 })
  })
})

describe('overview attention bank connections', () => {
  it('says when the bank itself ended a connection', () => {
    const item: AttentionItem = {
      kind: 'consent_revoked',
      at: '2026-12-22T00:00:00Z' as IsoDateTime,
      bankSession: { aspspName: 'Revolut' } as AttentionItem['bankSession'],
      account: null,
      syncRun: null,
      gap: null,
    }

    expect(toAttention([item])?.first).toEqual({ text: 'Revolut ended the connection and needs reconnecting', to: '/accounts' })
  })
})
