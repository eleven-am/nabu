import { formatDay } from '@/lib/dates/format'
import { describe, expect, it } from 'vitest'
import type { DecimalString, IsoDate, UncategorisedPayee } from '@/lib/contract/types'
import { toReviewRows } from './mappers'

function payee(overrides: Partial<UncategorisedPayee>): UncategorisedPayee {
  return {
    payeeKey: 'bakery',
    name: 'The Bakery',
    logo: null,
    paymentCount: 3,
    totals: [{ currency: 'EUR', total: '25.500' as DecimalString, count: 3 }],
    lastBookedOn: '2026-12-04' as IsoDate,
    ...overrides,
  }
}

describe('review rows', () => {
  it('has nothing to show when every payee is categorised', () => {
    expect(toReviewRows([])).toBeNull()
  })

  it('keeps the server order and names the payments, the last booking and each currency', () => {
    const view = toReviewRows([
      payee({ logo: { url: '/logos/bakery.png' }, totals: [{ currency: 'EUR', total: '25.500' as DecimalString, count: 2 }, { currency: 'USD', total: '7' as DecimalString, count: 1 }] }),
      payee({ payeeKey: 'kiosk', name: 'Kiosk', paymentCount: 1 }),
    ])

    expect(view?.rows.map((row) => row.payeeKey)).toEqual(['bakery', 'kiosk'])
    expect(view?.rows[0]).toMatchObject({
      name: 'The Bakery',
      logoUrl: '/logos/bakery.png',
      activity: `3 payments · last ${formatDay('2026-12-04' as IsoDate, true)}`,
      totals: [
        { currency: 'EUR', amount: '25.500' },
        { currency: 'USD', amount: '7' },
      ],
    })
    expect(view?.rows[1]).toMatchObject({ activity: expect.stringMatching(/^1 payment · last /) as unknown, logoUrl: null })
  })
})
