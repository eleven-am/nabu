import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DecimalString, IsoDate, RecurringGroupKind, RecurringPayment, RecurringSeries, RecurringTotal, RecurringView, Uuid } from '@/lib/contract/types'
import { recurringPageOf } from '../data/mappers'
import { recurringHistorySheet } from '../state/historySheet'
import { RecurringPage } from './RecurringPage'
import { RecurringHistorySheet } from './RecurringHistorySheet'

const model = vi.hoisted(() => ({ view: { state: 'empty' } as unknown, show: 'all', setShow: vi.fn(), notRecurring: vi.fn(), showHistory: vi.fn(), mark: vi.fn(), reads: {} as Record<string, unknown>, link: null as unknown }))

vi.mock('../hooks/useRecurringViewModel', () => ({
  useRecurringViewModel: () => ({
    view: model.view,
    hasMore: false,
    loadingMore: false,
    loadMore: () => undefined,
    query: '',
    setQuery: () => undefined,
    show: model.show,
    setShow: model.setShow,
    notRecurring: model.notRecurring,
    bringBack: () => undefined,
    showHistory: model.showHistory,
    busy: false,
  }),
}))

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, _variables: unknown, enabled = true) =>
    enabled ? { isPending: false, isError: false, error: null, data: model.reads[name] } : { isPending: true, isError: false, error: null, data: undefined },
  useNabuPages: (name: string, _variables: unknown, options: { enabled?: boolean } = {}) =>
    options.enabled === false
      ? { items: { isPending: true, isError: false, error: null, data: undefined }, hasMore: false, loadingMore: false, loadMore: () => undefined }
      : { items: { isPending: false, isError: false, error: null, data: model.reads[name] }, hasMore: false, loadingMore: false, loadMore: () => undefined },
  useNabuMutation: () => ({ mutateAsync: model.mark, isPending: false }),
}))

vi.mock('@tanstack/react-router', () => {
  const recordingLink = ({ to, search, children, onClick }: { to: string; search: Record<string, string>; children: unknown; onClick: () => void }) => {
    model.link = { to, search }
    return (
      <a href={to} onClick={onClick}>
        {children as never}
      </a>
    )
  }
  return { Link: recordingLink, createLink: () => recordingLink }
})

vi.mock('@/ui/Sheet', () => ({
  Sheet: ({ open, title, children }: { open: boolean; title: string; children: unknown }) =>
    open ? (
      <section role="dialog" aria-label={title}>
        {children as never}
      </section>
    ) : null,
}))

vi.mock('../hooks/useUpcomingBillsViewModel', () => ({
  useUpcomingBillsViewModel: () => ({
    state: 'ready',
    due: [{ key: 'EUR', text: '€120.50 due in the next 14 days' }],
    shortfalls: [{ key: 'account-1-EUR', text: 'Checking may not cover €16.50 due (balance €12.00)' }],
    notices: [],
  }),
}))

vi.mock('@/features/payees/components/PayeeLink', () => ({ PayeeLink: ({ children }: { children: unknown }) => <>{children as never}</> }))
vi.mock('@/ui/MerchantMark', () => ({ MerchantMark: () => null }))

vi.mock('@/ui/SearchBar', () => ({ SearchBar: () => null }))

function RecurringPageWithSheet() {
  return (
    <>
      <RecurringPage />
      <RecurringHistorySheet />
    </>
  )
}

afterEach(() => {
  cleanup()
  act(() => recurringHistorySheet.follow(null))
  model.notRecurring.mockReset()
  model.showHistory.mockReset()
  model.mark.mockReset()
  model.setShow.mockReset()
  model.show = 'all'
})

describe('RecurringPage', () => {
  it('shows the same upcoming bills summary as the overview', () => {
    render(<RecurringPageWithSheet />)

    expect(screen.getByText('€120.50 due in the next 14 days')).toBeTruthy()
    expect(screen.getByText('Checking may not cover €16.50 due (balance €12.00)')).toBeTruthy()
  })

  it('says on a row when the series changed price, in the tone of the direction', () => {
    showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({ amount: '15.99' as DecimalString, priceChange: { from: '12.99' as DecimalString, changedOn: '2026-12-03' as IsoDate }, priceChangeRecent: true })] }] })

    render(<RecurringPageWithSheet />)

    expect(screen.getByText('Was €12.99 · now €15.99 since 3 Dec').className).toContain('text-cat-amber')
  })

  it('shows what is still to pay and what was paid this month, with the server totals', () => {
    const gym = netflixSeries({ id: 'r2' as Uuid, name: 'Gym', amount: '30.000' as DecimalString, lastSeen: '2026-12-02' as IsoDate, nextExpected: '2027-01-02' as IsoDate, timing: 'paid' })
    showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({})] }, { kind: 'paid', series: [gym] }], summary: monthSummary })

    render(<RecurringPageWithSheet />)

    expect(screen.getAllByText('Still to pay in December')).toHaveLength(2)
    expect(screen.getByText('Paid in December')).toBeTruthy()
    expect(screen.getByText('paid 2 Dec · next 2 Jan 2027', { exact: false })).toBeTruthy()
    expect(screen.getByText('€45.99')).toBeTruthy()
  })

  it('labels an overdue series with its expected date and an ended one apart, from their timing', () => {
    showServer({
      groups: [
        { kind: 'maybe', series: [netflixSeries({ standing: 'late', timing: 'overdue', nextExpected: '2026-12-05' as IsoDate })] },
        { kind: 'ended', series: [netflixSeries({ id: 'r2' as Uuid, name: 'Gym', origin: 'user', standing: 'ended', timing: 'ended', lastSeen: '2026-08-02' as IsoDate })] },
      ],
    })

    render(<RecurringPageWithSheet />)

    const late = screen.getByRole('heading', { name: 'Maybe' }).closest('section') as HTMLElement
    expect(within(late).getByText('Overdue since 5 Dec', { exact: false })).toBeTruthy()
    const ended = screen.getByRole('heading', { name: 'Ended' }).closest('section') as HTMLElement
    expect(within(ended).getByText('Ended · last paid 2 Aug', { exact: false })).toBeTruthy()
    expect(within(ended).getByText('Gym')).toBeTruthy()
  })

  it('shows the groups and the summary the server sends for each filter', () => {
    const insurance = netflixSeries({ id: 'r2' as Uuid, name: 'Insurance', amount: '90.000' as DecimalString, frequency: 'quarterly', standing: 'late', timing: 'overdue', lastSeen: '2026-06-10' as IsoDate, nextExpected: '2026-09-10' as IsoDate })
    model.show = 'due'
    showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({})] }, { kind: 'paid', series: [] }], summary: monthSummary })
    render(<RecurringPageWithSheet />)
    expect(screen.getByRole('heading', { name: 'Still to pay in December' })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: 'Maybe' })).toBeNull()
    expect(screen.getByText('December in total')).toBeTruthy()
    expect(screen.getByText('€45.99')).toBeTruthy()
    cleanup()

    model.show = 'maybe'
    showServer({ groups: [{ kind: 'maybe', series: [insurance] }], summary: [{ kind: 'maybe', totals: [{ currency: 'EUR', amount: '90' as DecimalString }], omitted: 0 }] })
    render(<RecurringPageWithSheet />)
    expect(screen.queryByRole('heading', { name: 'Still to pay in December' })).toBeNull()
    expect(within(screen.getByRole('heading', { name: 'Maybe' }).closest('section') as HTMLElement).getByText('Insurance')).toBeTruthy()
    expect(screen.queryByText('December in total')).toBeNull()
    expect(screen.getByText('Maybe', { selector: 'p' })).toBeTruthy()
    expect(screen.getAllByText('€90.00')).toHaveLength(2)
  })

  it('asks for the chosen filter when one is picked', () => {
    showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({})] }] })

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('radio', { name: 'Due this month' }))

    expect(model.setShow).toHaveBeenCalledWith('due')
  })

  it('says a fixed series costs its amount each time and a varying one varies', () => {
    showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({}), netflixSeries({ id: 'r2' as Uuid, name: 'Electricity', pricing: 'varying' })] }] })

    render(<RecurringPageWithSheet />)

    expect(screen.getByText(/^Monthly · €15\.99 each time · next/)).toBeTruthy()
    expect(screen.getByText(/^Monthly · amount varies · next/)).toBeTruthy()
  })
})

describe('the payment history of a recurring series', () => {
  it('opens from a row and lists every payment with its date, amount and account, newest first', () => {
    showHistoryOfNetflix()

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('button', { name: /Netflix/ }))

    const sheet = screen.getByRole('dialog', { name: 'Netflix' })
    const payments = within(within(sheet).getByRole('region', { name: 'Payments' })).getAllByRole('listitem')
    expect(payments.map((payment) => payment.textContent)).toEqual([expect.stringContaining('20 Nov 2026'), expect.stringContaining('20 Oct 2026')])
    expect(payments[0]?.textContent).toContain('Boursorama')
    expect(payments[0]?.textContent).toContain('15.99')
  })

  it('stays closed when the row is marked not recurring', () => {
    showHistoryOfNetflix()

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('button', { name: 'Not recurring' }))

    expect(model.notRecurring).toHaveBeenCalledWith('r1', 'Netflix')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('re-marks the series from its newest payment as varying when Amount varies is switched on', async () => {
    showHistoryOfNetflix()
    model.mark.mockResolvedValue(netflixSeries({ pricing: 'varying' }))

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('button', { name: /Netflix/ }))
    const amountVaries = screen.getByRole('switch', { name: 'Amount varies' })
    expect(amountVaries.getAttribute('aria-checked')).toBe('false')
    await act(async () => {
      fireEvent.click(amountVaries)
    })

    expect(model.mark).toHaveBeenCalledWith({ eventId: 'p2', frequency: 'monthly', pricing: 'varying' })
  })

  it('shows Amount varies switched on while the change is being saved', async () => {
    showHistoryOfNetflix()
    model.mark.mockReturnValueOnce(new Promise(() => undefined))

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('button', { name: /Netflix/ }))
    await act(async () => {
      fireEvent.click(screen.getByRole('switch', { name: 'Amount varies' }))
    })

    expect(screen.getByRole('switch', { name: 'Amount varies' }).getAttribute('aria-checked')).toBe('true')
  })

  it('links to a transaction search for the payee name', () => {
    showHistoryOfNetflix()

    render(<RecurringPageWithSheet />)
    fireEvent.click(screen.getByRole('button', { name: /Netflix/ }))

    expect(screen.getByRole('link', { name: 'Search transactions for Netflix' })).toBeTruthy()
    expect(model.link).toEqual({ to: '/transactions', search: { payee: 'netflix' } })
  })
})

function showHistoryOfNetflix() {
  showServer({ groups: [{ kind: 'to_pay', series: [netflixSeries({})] }] })
  model.showHistory.mockImplementation((id: Uuid) => recurringHistorySheet.follow(id))
  const series = netflixSeries({})
  const payment = (id: string, date: string): RecurringPayment => ({ id: id as Uuid, date: date as IsoDate, amount: '15.99' as DecimalString, currency: 'EUR', accountName: 'Boursorama' })
  model.reads = { recurringSeriesById: series, recurringPayments: [payment('p2', '2026-11-20'), payment('p1', '2026-10-20')] }
}

function netflixSeries(overrides: Partial<RecurringSeries>): RecurringSeries {
  return {
    id: 'r1' as Uuid,
    payeeKey: 'netflix',
    name: 'Netflix',
    currency: 'EUR',
    amount: '15.99' as DecimalString,
    frequency: 'monthly',
    pricing: 'fixed',
    standing: 'due',
    timing: 'upcoming',
    status: 'active',
    origin: 'detected',
    lastSeen: '2026-11-20' as IsoDate,
    occurrences: 2,
    priceChange: null,
    priceChangeRecent: false,
    nextExpected: '2026-12-20' as IsoDate,
    category: null,
    logo: null,
    ...overrides,
  }
}

const monthSummary: RecurringTotal[] = [
  { kind: 'to_pay', totals: [{ currency: 'EUR', amount: '15.99' as DecimalString }], omitted: 0 },
  { kind: 'paid', totals: [{ currency: 'EUR', amount: '30' as DecimalString }], omitted: 0 },
  { kind: 'month', totals: [{ currency: 'EUR', amount: '45.99' as DecimalString }], omitted: 0 },
]

type ServerGroups = { groups?: { kind: RecurringGroupKind; series: RecurringSeries[] }[] }

function showServer({ groups = [], ...view }: Partial<Omit<RecurringView, 'groups'>> & ServerGroups) {
  const entries = groups.flatMap((group) => group.series.map((series) => ({ group: group.kind, series })))
  const server: RecurringView = {
    month: '2026-12-01' as IsoDate,
    groups: groups.filter((group) => group.kind !== 'hidden').map((group) => group.kind),
    hidden: 0,
    summary: [],
    searching: false,
    matched: 0,
    following: 0,
    empty: false,
    ...view,
  }
  model.view = { state: 'ready', ...recurringPageOf(server, entries, '2026-12-08' as IsoDate) }
}
