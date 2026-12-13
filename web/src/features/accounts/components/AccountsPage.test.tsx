import { cleanup, render, screen } from '@testing-library/react'
import { RouterProvider } from '@tanstack/react-router'
import { appRouterAt } from '@/testing/appRouter'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString } from '@/lib/contract/types'
import type { AccountView, BankGroupView } from '../data/mappers'
import { AccountsPage } from './AccountsPage'

const trace = ['10.00', '12.00', '11.00'] as DecimalString[]

function account(id: string, name: string, balance: string | null): AccountView {
  return { id, name, ibanTail: '•• 1234', currency: 'EUR', balanceReported: true, balance: balance as DecimalString | null, trace, gapNotice: null }
}

const debitCard: AccountView = { id: 'debit', name: 'Debit Card', ibanTail: '•• 9876', currency: 'EUR', balanceReported: false, balance: null, trace: ['0', '0'] as DecimalString[], gapNotice: null }

function bank(id: string, name: string, accounts: AccountView[]): BankGroupView {
  return { id, name, country: 'FR', access: { validUntil: null, until: '1 March', ending: false, ended: false }, accounts }
}

const banks = [
  bank('amex', 'American Express', [account('card', 'Platinum Card', '-100000.00')]),
  bank('bnp', 'BNP Paribas', [account('main', 'Main', '5.00'), account('savings', 'Savings', null)]),
  bank('bourso', 'Boursorama', [debitCard]),
]

vi.mock('@/features/sync/components/SyncStatus', () => ({ SyncStatus: () => null }))

vi.mock('../hooks/useAccountsViewModel', () => ({
  useAccountsViewModel: () => ({
    view: { state: 'ready', banks, notices: [] },
    hasMoreAccounts: false,
    loadingMoreAccounts: false,
    loadMoreAccounts: vi.fn(),
    recentSyncs: { state: 'loading' },
    bankingMissing: false,
    isAdmin: true,
    connectBank: vi.fn(),
    reconnectTo: vi.fn(),
    reconnecting: false,
  }),
}))

function columnsOf(row: HTMLElement) {
  const [details, sparkline, amount] = Array.from(row.children)
  if (!details || !sparkline || !amount) throw new Error('account row is missing a column')
  return { sparkline, amount }
}

async function renderAccounts() {
  render(<RouterProvider router={appRouterAt('/accounts', [{ path: 'accounts', component: AccountsPage }], () => null) as never} />)
  await screen.findByText('Platinum Card')
}

describe('AccountsPage', () => {
  afterEach(cleanup)

  it('lines every sparkline and amount up in the same fixed-width columns', async () => {
    await renderAccounts()
    const rows = screen.getAllByRole('listitem').slice(0, 3)
    expect(rows).toHaveLength(3)
    const reference = rows[0] as HTMLElement
    const referenceColumns = columnsOf(reference)
    expect(reference.className).toMatch(/grid-cols-\[minmax\(0,1fr\)_7\.5rem\]/)
    expect(reference.className).toMatch(/md:grid-cols-\[minmax\(0,1fr\)_200px_7\.5rem\]/)
    for (const row of rows) {
      const { sparkline, amount } = columnsOf(row)
      expect(row.className).toBe(reference.className)
      expect(sparkline.className).toBe(referenceColumns.sparkline.className)
      expect(amount.className).toBe(referenceColumns.amount.className)
      expect(sparkline.querySelector('svg')).toBeTruthy()
    }
  })

  it('right-aligns amounts in tabular figures so decimals line up', async () => {
    await renderAccounts()
    for (const row of screen.getAllByRole('listitem').slice(0, 2)) {
      const { amount } = columnsOf(row)
      expect(amount.className).toMatch(/\btext-right\b/)
      expect(amount.querySelector('.figures')).toBeTruthy()
    }
  })

  it('draws a flat sparkline and no amount for an account whose bank reports no real balance', async () => {
    await renderAccounts()
    const row = screen.getByText('Debit Card').closest('li') as HTMLElement
    const { sparkline, amount } = columnsOf(row)
    const line = sparkline.querySelector('svg path[stroke]') as SVGPathElement
    expect(line).toBeTruthy()
    const heights = new Set([...(line.getAttribute('d') ?? '').matchAll(/,(-?[\d.]+)/g)].map((match) => match[1]))
    expect(heights.size).toBe(1)
    expect(amount.textContent).toBe('')
    expect(screen.getByText('•• 9876')).toBeTruthy()
  })
})
