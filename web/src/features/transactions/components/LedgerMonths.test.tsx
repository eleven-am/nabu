import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, Uuid } from '@/lib/contract/types'
import { ledgerEvent } from '../data/events.fixture'
import { groupByMonth } from '../data/mappers'
import { LedgerMonths } from './LedgerMonths'

vi.mock('@/features/payees/components/PayeeLink', () => ({ PayeeLink: ({ children }: { children: unknown }) => <span>{children as never}</span> }))
vi.mock('@/ui/MerchantMark', () => ({ MerchantMark: () => null }))

afterEach(cleanup)

const events = [
  ledgerEvent({ id: '1' as Uuid, date: '2026-12-01' as IsoDate, payeeName: 'Lidl' }),
  ledgerEvent({ id: '2' as Uuid, date: '2026-11-30' as IsoDate, payeeName: 'Carrefour', payeeKey: 'carrefour' }),
  ledgerEvent({ id: '3' as Uuid, date: '2025-12-31' as IsoDate, payeeName: 'Fnac', payeeKey: 'fnac' }),
]

describe('transactions split into months', () => {
  it('shows one divider per month, each with its year, above that month’s day headings', () => {
    render(<LedgerMonths months={groupByMonth({ events, today: '2026-12-10' as IsoDate, totals: null })} onOpen={vi.fn()} />)

    expect(screen.getAllByRole('heading', { level: 2 }).map((heading) => heading.textContent)).toEqual(['December 2026', '1 Dec', 'November 2026', '30 Nov', 'December 2025', '31 Dec 2025'])
  })

  it('keeps each row under the divider of its own month, which scrolls with the list', () => {
    render(<LedgerMonths months={groupByMonth({ events, today: '2026-12-10' as IsoDate, totals: null })} onOpen={vi.fn()} />)

    for (const [month, payee] of [['December 2026', 'Lidl'], ['November 2026', 'Carrefour'], ['December 2025', 'Fnac']] as const) {
      const region = screen.getByRole('region', { name: month })
      const divider = within(region).getByRole('heading', { name: month }).parentElement as HTMLElement
      expect(divider.className).not.toMatch(/\bsticky\b/)
      expect(within(region).getByText(payee)).toBeTruthy()
    }
  })

  it('shows the server totals beside the month name inside its divider line', () => {
    const totals = [{ month: '2026-11-01' as IsoDate, currency: 'EUR', spent: '812.40' as DecimalString, received: '3000.00' as DecimalString }]
    render(<LedgerMonths months={groupByMonth({ events, today: '2026-12-10' as IsoDate, totals })} onOpen={vi.fn()} />)

    const november = screen.getByRole('region', { name: 'November 2026' })
    const divider = within(november).getByRole('heading', { name: 'November 2026' }).parentElement as HTMLElement
    expect(within(divider).getByText('spent €812.40 · received €3,000.00')).toBeTruthy()
    expect(within(screen.getByRole('region', { name: 'December 2026' })).queryByText(/spent/)).toBeNull()
  })

  it('puts each currency total on its own line under the month name when the list is narrow, without the separator dot', () => {
    const totals = [
      { month: '2026-11-01' as IsoDate, currency: 'EUR', spent: '812.40' as DecimalString, received: '3000.00' as DecimalString },
      { month: '2026-11-01' as IsoDate, currency: 'GBP', spent: '20.00' as DecimalString, received: '0.00' as DecimalString },
    ]
    render(<LedgerMonths months={groupByMonth({ events, today: '2026-12-10' as IsoDate, totals })} onOpen={vi.fn()} />)

    const november = screen.getByRole('region', { name: 'November 2026' })
    expect(november.className).toMatch(/@container/)
    const divider = within(november).getByRole('heading', { name: 'November 2026' }).parentElement as HTMLElement
    for (const text of ['spent €812.40 · received €3,000.00', 'spent £20.00 · received £0.00']) {
      const line = within(divider).getByText(text).parentElement as HTMLElement
      expect(line.className).toMatch(/whitespace-nowrap/)
      const dot = within(line).getByText('·')
      expect(dot.className.split(' ')).toEqual(expect.arrayContaining(['hidden', '@lg:inline']))
    }
  })
})
