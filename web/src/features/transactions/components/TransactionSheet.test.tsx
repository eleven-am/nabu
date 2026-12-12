import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, Uuid } from '@/lib/contract/types'
import type { BankLine } from '@/lib/contract/types'
import { bankLine, ledgerEvent, savingsAccount } from '../data/events.fixture'
import { bankLineOf, toRow, type TransactionRowView } from '../data/mappers'
import { TransactionSheet } from './TransactionSheet'

const model = vi.hoisted(() => ({ current: undefined as unknown }))

vi.mock('../hooks/useTransactionSheetViewModel', () => ({ useTransactionSheetViewModel: () => model.current }))
vi.mock('@/features/payees/components/PayeeLink', () => ({ PayeeLink: ({ children }: { children: unknown }) => <>{children as never}</> }))
vi.mock('@/ui/Sheet', () => ({ Sheet: ({ children }: { children: unknown }) => <div>{children as never}</div> }))
vi.mock('@/features/tabs/components/TabMembership', () => ({ TabMembership: ({ eventId }: { eventId: string }) => <div>tabs of {eventId}</div> }))

const actions = ['keepSeparate', 'mergeWith', 'samePayeeAs', 'split', 'confirmMove', 'notAMove', 'isRefund', 'isIncome', 'notSamePayee', 'chooseMove', 'refineMove', 'assign', 'uncategorise', 'resetToAutomatic', 'editWebsite', 'saveWebsite', 'setScope', 'close', 'dismissRecurring', 'restoreRecurring', 'markRecurring', 'trackAtThisPrice'] as const

const secondLine = bankLine({ id: '00000000-0000-0000-0000-0000000000f2' as Uuid, accountID: savingsAccount, accountName: 'Savings', date: '2026-12-02' as IsoDate, amount: '12.34' as DecimalString, text: 'VOLTA CB*9012' })

function linesOf(lines: BankLine[]) {
  return { lines: { state: 'ready', lines: lines.map(bankLineOf) }, hasMoreLines: false, loadingMoreLines: false, loadMoreLines: vi.fn() }
}

function viewOf(row: TransactionRowView, extra: Record<string, unknown> = {}) {
  return {
    open: true,
    row,
    receiptUrl: `/v1/transactions/${row.id}/receipt.pdf?timezone=Europe%2FParis`,
    ...linesOf([bankLine(), secondLine]),
    busy: false,
    stalled: false,
    scope: 'payee',
    canUsePayee: row.filedByPayee,
    canUncategorise: !row.filedByPayee,
    categorised: row.kind !== 'move',
    current: { name: 'Uncategorised', color: '#999', source: 'set automatically', hint: null },
    options: [],
    accounts: [{ id: savingsAccount, label: 'Savings · Revolut' }],
    move: null,
    moneyIn: row.kind === 'income' || row.kind === 'refund',
    recurring: { state: 'empty' },
    canMarkRecurring: false,
    trackablePrice: null,
    website: null,
    ...Object.fromEntries(actions.map((name) => [name, vi.fn()])),
    ...extra,
  }
}

const memberSeries = { id: 'series-1' as Uuid, name: 'Canal+', cadence: 'Monthly', priceTerms: '€216.00 each time', timing: 'next 7 Jan 2027', terms: 'Monthly · €216.00 each time', line: 'Monthly · €216.00 each time · next 7 Jan 2027', nextExpected: '2027-01-07' as IsoDate, hidden: false }

const copied = toRow(ledgerEvent({ groupedBy: 'cardCopy', lineCount: 2 }))

describe('TransactionSheet', () => {
  afterEach(cleanup)

  beforeEach(() => {
    model.current = viewOf(copied)
  })

  it('shows every bank line with its account, date and exact text, and why they are grouped', () => {
    render(<TransactionSheet />)

    const lines = screen.getByRole('region', { name: 'Bank lines' })
    expect(lines.textContent).toContain('The card line and the account line are the same purchase')
    expect(lines.textContent).toContain('CARTE 01/12/26 LIDL')
    expect(lines.textContent).toContain('VOLTA CB*9012')
    expect(lines.textContent).toContain('Savings')
  })

  it('downloads the receipt and lists the tabs of the payment', () => {
    render(<TransactionSheet />)

    const row = (model.current as { row: TransactionRowView }).row
    const receipt = screen.getByRole('link', { name: 'Download receipt' })
    expect(receipt.getAttribute('href')).toBe(`/v1/transactions/${row.id}/receipt.pdf?timezone=Europe%2FParis`)
    expect(receipt.hasAttribute('download')).toBe(true)
    expect(screen.getByText(`tabs of ${row.id}`)).toBeTruthy()
  })

  it('shows all seven bank lines of a payment instead of counting the ones past six', () => {
    const seven = Array.from({ length: 7 }, (_, index) => bankLine({ id: `00000000-0000-0000-0000-00000000010${index}` as Uuid, text: `LINE ${index + 1}` }))
    model.current = viewOf(toRow(ledgerEvent({ groupedBy: 'cardCopy', lineCount: 7 })), linesOf(seven))
    render(<TransactionSheet />)

    const lines = screen.getByRole('region', { name: 'Bank lines' })
    for (let index = 1; index <= 7; index += 1) expect(lines.textContent).toContain(`LINE ${index}`)
    expect(lines.textContent).not.toMatch(/more lines?/)
  })

  it('splits one line off an event of several', () => {
    render(<TransactionSheet />)

    fireEvent.click(screen.getAllByRole('button', { name: 'Split' })[1] as HTMLElement)

    expect((model.current as { split: ReturnType<typeof vi.fn> }).split).toHaveBeenCalledWith(secondLine.id)
  })

  it('marks a purchase as recurring at the cadence picked', () => {
    model.current = viewOf(toRow(ledgerEvent()), { canMarkRecurring: true })
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'Every quarter' }))

    expect((model.current as { markRecurring: ReturnType<typeof vi.fn> }).markRecurring).toHaveBeenCalledWith('quarterly')
  })

  it('shows the series this payment belongs to with its price terms and no new mark', () => {
    model.current = viewOf(toRow(ledgerEvent()), { recurring: { state: 'ready', series: memberSeries } })
    render(<TransactionSheet />)

    expect(screen.getByText('Monthly · €216.00 each time · next 7 Jan 2027')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Not recurring' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Track this price separately' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Monthly' })).toBeNull()
  })

  it('offers to mark a payment outside any series, or to track it at its price when the payee has a series', () => {
    model.current = viewOf(toRow(ledgerEvent()), { canMarkRecurring: true, trackablePrice: '€54.00' })
    render(<TransactionSheet />)

    expect(screen.queryByRole('button', { name: 'Not recurring' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Monthly' })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Track this price separately' }))

    expect((model.current as { trackAtThisPrice: ReturnType<typeof vi.fn> }).trackAtThisPrice).toHaveBeenCalled()
  })

  it('offers to restore a hidden series this payment belongs to', () => {
    model.current = viewOf(toRow(ledgerEvent()), { recurring: { state: 'ready', series: { ...memberSeries, hidden: true } } })
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'Restore' }))

    expect((model.current as { restoreRecurring: ReturnType<typeof vi.fn> }).restoreRecurring).toHaveBeenCalled()
  })

  it('offers merge, move and same payee for a purchase, and no split for a single line', () => {
    model.current = viewOf(toRow(ledgerEvent()), linesOf([bankLine()]))
    render(<TransactionSheet />)

    for (const [name, action] of [['Merge with…', 'mergeWith'], ['This is a move between my accounts', 'chooseMove'], ['Same payee as…', 'samePayeeAs']] as const) {
      fireEvent.click(screen.getByRole('button', { name }))
      expect((model.current as Record<string, ReturnType<typeof vi.fn>>)[action], name).toHaveBeenCalled()
    }
    expect(screen.queryByRole('button', { name: 'Split' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Not a move' })).toBeNull()
  })

  it('offers not a move and picking the other account for a one-sided move, and no category', () => {
    model.current = viewOf(toRow(ledgerEvent({ kind: 'move', moveKind: 'transfer', payeeKey: '', doubt: 'otherSideUnknown', groupedBy: 'oneSidedMove' })))
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'Not a move' }))
    expect((model.current as { notAMove: ReturnType<typeof vi.fn> }).notAMove).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Pick the other account' })).toBeTruthy()
    expect(screen.getByText(/the other account is unknown/)).toBeTruthy()
    expect(screen.queryByText('Change category')).toBeNull()
  })

  it('offers refund or income for money in, whichever it is not', () => {
    model.current = viewOf(toRow(ledgerEvent({ kind: 'income', direction: 'credit' })))
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'This is a refund' }))
    expect((model.current as { isRefund: ReturnType<typeof vi.fn> }).isRefund).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'This is income' })).toBeNull()
  })

  it('shows a payee merged by website with its undo', () => {
    model.current = viewOf(toRow(ledgerEvent({ payeeName: 'Anthropic', payeeMerge: { payeeKey: 'anthropicireland', name: 'Anthropic Ireland', source: 'website' } })))
    render(<TransactionSheet />)

    expect(screen.getByText(/Anthropic Ireland is the same payee as Anthropic \(same website\)/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Not the same payee' }))
    expect((model.current as { notSamePayee: ReturnType<typeof vi.fn> }).notSamePayee).toHaveBeenCalled()
  })

  it('offers to decide a possible move either way', () => {
    model.current = viewOf(toRow(ledgerEvent({ doubt: 'possibleMove' })))
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'Not a move' }))
    expect((model.current as { notAMove: ReturnType<typeof vi.fn> }).notAMove).toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'This is a move between my accounts' })).toBeTruthy()
  })

  it('offers to keep a possible duplicate separate', () => {
    model.current = viewOf(toRow(ledgerEvent({ doubt: 'possibleDuplicate' })))
    render(<TransactionSheet />)

    fireEvent.click(screen.getByRole('button', { name: 'Keep separate' }))
    expect((model.current as { keepSeparate: ReturnType<typeof vi.fn> }).keepSeparate).toHaveBeenCalled()
  })

  it('offers income, refund and card bill for a card credit that needs a look', () => {
    model.current = viewOf(toRow(ledgerEvent({ kind: 'income', direction: 'credit', doubt: 'billOrRefund' })))
    render(<TransactionSheet />)

    for (const name of ['This is income', 'This is a refund', 'This is a move between my accounts']) expect(screen.getByRole('button', { name }), name).toBeTruthy()
  })

  it('asks which account a move went to and whether to remember the payee', () => {
    model.current = viewOf(toRow(ledgerEvent()), { move: { accountId: '', alwaysForPayee: false } })
    render(<TransactionSheet />)

    fireEvent.change(screen.getByLabelText('Other account'), { target: { value: savingsAccount } })
    expect((model.current as { refineMove: ReturnType<typeof vi.fn> }).refineMove).toHaveBeenCalledWith({ accountId: savingsAccount })
    fireEvent.click(screen.getByRole('checkbox'))
    expect((model.current as { refineMove: ReturnType<typeof vi.fn> }).refineMove).toHaveBeenCalledWith({ alwaysForPayee: true })
    fireEvent.submit(screen.getByRole('form', { name: 'Move between my accounts' }))
    expect((model.current as { confirmMove: ReturnType<typeof vi.fn> }).confirmMove).toHaveBeenCalled()
  })

  it('says that always for the payee sends every line from it to the chosen account', () => {
    const row = toRow(ledgerEvent())
    model.current = viewOf(row, { move: { accountId: savingsAccount, alwaysForPayee: false } })
    const { rerender } = render(<TransactionSheet />)

    expect(screen.getByRole('checkbox', { name: `Every line from ${row.name} is a move to Savings · Revolut` })).toBeTruthy()

    model.current = viewOf(row, { move: { accountId: '', alwaysForPayee: false } })
    rerender(<TransactionSheet />)
    expect(screen.getByRole('checkbox', { name: `Every line from ${row.name} is a move between my accounts` })).toBeTruthy()
  })
})
