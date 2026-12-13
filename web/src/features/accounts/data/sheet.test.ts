import { describe, expect, it } from 'vitest'
import { accountChartsOf } from './sheet'
import type { AccountChart } from '../state/sheet'

describe('accountChartsOf', () => {
  it('offers the balance and the one In and out chart, with no separate transfers chart', () => {
    expect(accountChartsOf('balance', { balance: true }).options.map((option) => option.value)).toEqual(['balance', 'flows'])
    expect(accountChartsOf('flows', { balance: false }).options.map((option) => option.value)).toEqual(['flows'])
  })

  it('falls back to the flows chart when a stale transfers choice is held', () => {
    expect(accountChartsOf('transfers' as AccountChart, { balance: false }).shown).toBe('flows')
  })
})
