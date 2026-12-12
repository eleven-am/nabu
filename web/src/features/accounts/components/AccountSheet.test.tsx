import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { RouterProvider } from '@tanstack/react-router'
import type { Balance, BankSession, DecimalString, HeldAccount, IsoDate, IsoDateTime, TransactionGroup, Uuid } from '@/lib/contract/types'
import { appRouterAt } from '@/testing/appRouter'
import { ledgerEvent } from '@/features/transactions/data/events.fixture'
import { accountSheet } from '../state/sheet'
import { AccountSheet } from './AccountSheet'
import { AccountsPage } from './AccountsPage'

const mainId = '6f1c2d3e-4a5b-4c6d-8e7f-9a0b1c2d3e4f' as Uuid
const savingsId = '2a3b4c5d-6e7f-4a8b-9c0d-1e2f3a4b5c6d' as Uuid
const goneId = '9e8d7c6b-5a4f-4e3d-8c2b-1a0f9e8d7c6b' as Uuid
const unlistedId = '3c4d5e6f-7a8b-4c9d-8e0f-1a2b3c4d5e6f' as Uuid
const cardId = '5b6c7d8e-9f0a-4b1c-8d2e-3f4a5b6c7d8e' as Uuid

const reads = vi.hoisted(() => ({ variables: {} as Record<string, unknown[]>, mutations: [] as [string, unknown][], hasMore: false, loadMore: vi.fn() }))

function accountOf(id: Uuid, name: string) {
  return { id, bankSessionID: null, iban: null, displayName: name, ibanTail: '•• 1234', currency: 'EUR', accountType: 'CACC', balanceIsFiller: false, currentBalance: null, balanceHistory: [] }
}

const session: BankSession = {
  id: 's1' as Uuid,
  aspspName: 'BNP Paribas',
  aspspCountry: 'FR',
  state: 'active',
  isCurrent: true,
  currentSessionId: 's1' as Uuid,
  validUntil: '2027-03-01T00:00:00Z' as IsoDateTime,
  createdAt: null,
  bankState: 'active',
  bankValidUntil: '2027-03-01T00:00:00Z' as IsoDateTime,
  bankStateChanges: [],
}

const mainBalance: Balance = { id: null, accountID: mainId, balanceType: null, asOf: '2026-12-09' as IsoDate, amount: '512.00' as DecimalString, currency: null }

const cardFiller: Balance = { ...mainBalance, accountID: cardId, amount: '0.000' as DecimalString }

const held: HeldAccount[] = [
  { account: { ...accountOf(mainId, 'Main'), currentBalance: mainBalance, balanceHistory: [mainBalance] }, session },
  { account: accountOf(savingsId, 'Savings'), session },
  { account: { ...accountOf(cardId, 'Debit Card'), balanceIsFiller: true, currentBalance: cardFiller, balanceHistory: [cardFiller] }, session },
]

function heldAccount(accountId: Uuid): HeldAccount | null {
  const listed = held.find((candidate) => candidate.account.id === accountId)
  return listed ?? (accountId === unlistedId ? { account: accountOf(unlistedId, 'Old savings'), session } : null)
}

function groupOf(direction: 'credit' | 'debit', transfer: boolean, amount: string): TransactionGroup {
  return { key: { bucket: '2026-12-01' as IsoDate, direction, transfer }, sum: { amount: amount as DecimalString } }
}

const spending = [groupOf('debit', false, '40.00'), groupOf('credit', false, '900.00')]
const moved = [groupOf('debit', true, '200.00')]

const byName: Record<string, unknown> = {
  activityStart: null,
  balanceTrend: [{ currency: 'EUR', points: [{ date: '2026-11-30', total: '400' }, { date: '2026-12-09', total: '512' }] }],
  transactionGroups: [],
  syncAvailability: { state: 'available', availableAt: null },
}

const pagesByName: Record<string, unknown[]> = { bankAccounts: held, syncHistory: [] }

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: unknown, enabled = true) => {
    if (!enabled) return { isPending: true, isError: false, isSuccess: false, isPlaceholderData: false, error: null, data: undefined }
    reads.variables[name] = [...(reads.variables[name] ?? []), variables]
    const data = name === 'heldAccount' ? heldAccount((variables as { accountId: Uuid }).accountId) : byName[name]
    return { isPending: false, isError: false, isSuccess: true, isPlaceholderData: false, error: null, data }
  },
  useNabuPages: (name: string, variables: { filter?: { accountID?: string } } | undefined) => {
    const feed = name === 'transactions'
    const data = feed ? (variables?.filter?.accountID === mainId ? [ledgerEvent({ id: 'e1' as Uuid, accountID: mainId, payeeName: 'Boulangerie', payeeKey: 'boulangerie' })] : []) : (pagesByName[name] ?? [])
    return { items: { isPending: false, isError: false, error: null, data }, hasMore: feed && reads.hasMore, loadingMore: false, loadMore: feed ? reads.loadMore : vi.fn() }
  },
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
  useNabuMutation: (name: string) => ({
    mutateAsync: (variables: unknown) => {
      reads.mutations.push([name, variables])
      return Promise.resolve(true)
    },
    isPending: false,
  }),
}))

class VisibleAtOnce {
  constructor(private readonly onChange: (entries: { isIntersecting: boolean }[]) => void) {}
  observe() {
    this.onChange([{ isIntersecting: true }])
  }
  disconnect() {}
}

function renderAt(entry: string) {
  const router = appRouterAt(entry, [{ path: 'accounts', component: AccountsPage }], AccountSheet)
  render(<RouterProvider router={router as never} />)
  return router
}

beforeEach(() => {
  accountSheet.follow(null)
  byName.transactionGroups = []
  reads.variables = {}
  reads.mutations = []
  reads.hasMore = false
  reads.loadMore.mockClear()
  vi.stubGlobal('IntersectionObserver', VisibleAtOnce)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the account sheet', () => {
  it('opens from an account row into the address bar', async () => {
    const router = renderAt('/accounts')

    fireEvent.click(await screen.findByRole('link', { name: 'Main' }))

    expect(await screen.findByRole('dialog', { name: 'Main' })).toBeTruthy()
    expect(router.state.location.pathname).toBe('/accounts')
    expect(router.state.location.search).toEqual({ accountSheet: mainId })
  })

  it('is open again after a reload of its address', async () => {
    renderAt(`/accounts?accountSheet=${mainId}`)

    expect(await screen.findByRole('dialog', { name: 'Main' })).toBeTruthy()
    expect(await screen.findByText('Boulangerie')).toBeTruthy()
  })

  it('opens an account the Accounts page has not loaded, reading it by its id', async () => {
    renderAt(`/accounts?accountSheet=${unlistedId}`)

    expect(await screen.findByRole('dialog', { name: 'Old savings' })).toBeTruthy()
  })

  it('syncs and shows the availability of the account’s own bank connection', async () => {
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })

    fireEvent.click(within(sheet).getByRole('button', { name: 'Sync now' }))

    await waitFor(() => expect(reads.mutations).toContainEqual(['requestSync', { bankSessionId: 's1' }]))
    expect(reads.variables.syncAvailability).toContainEqual({ bankSessionId: 's1' })
  })

  it('reads the balance history and the money in and out of that account only', async () => {
    renderAt(`/accounts?accountSheet=${mainId}`)
    await screen.findByRole('dialog', { name: 'Main' })

    expect(reads.variables.balanceTrend?.length).toBeGreaterThan(0)
    expect(reads.variables.transactionGroups?.length).toBeGreaterThan(0)
    for (const variables of [...(reads.variables.balanceTrend ?? []), ...(reads.variables.transactionGroups ?? [])]) {
      expect(variables).toMatchObject({ account: mainId })
    }
  })

  it('loads more of the account’s transactions when the end of the list comes into view', async () => {
    reads.hasMore = true
    renderAt(`/accounts?accountSheet=${mainId}`)
    await screen.findByText('Boulangerie')

    await waitFor(() => expect(reads.loadMore).toHaveBeenCalled())
  })

  it('clears an account that no longer exists from the address, keeping the page', async () => {
    const router = renderAt(`/accounts?accountSheet=${goneId}`)

    await waitFor(() => expect(router.state.location.search).toEqual({}))
    expect(router.state.location.pathname).toBe('/accounts')
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

describe('the account sheet charts', () => {
  function chartTab(sheet: HTMLElement, name: string) {
    return within(within(sheet).getByRole('radiogroup', { name: 'Chart' })).queryByRole('radio', { name })
  }

  it('shows one chart at a time, switched by its tab', async () => {
    byName.transactionGroups = [...spending, ...moved]
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })

    expect(within(sheet).getByLabelText('Balance over time')).toBeTruthy()
    expect(within(sheet).queryByLabelText('Money in and out')).toBeNull()

    fireEvent.click(chartTab(sheet, 'In and out') as HTMLElement)
    expect(within(sheet).getByLabelText('Money in and out')).toBeTruthy()
    expect(within(sheet).queryByLabelText('Balance over time')).toBeNull()

    fireEvent.click(chartTab(sheet, 'Between accounts') as HTMLElement)
    expect(within(sheet).getByLabelText('Moved between your accounts')).toBeTruthy()
    expect(within(sheet).queryByLabelText('Money in and out')).toBeNull()
  })

  it('offers no Between accounts tab when nothing moved between the accounts', async () => {
    byName.transactionGroups = spending
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })

    expect(chartTab(sheet, 'Balance')).toBeTruthy()
    expect(chartTab(sheet, 'In and out')).toBeTruthy()
    expect(chartTab(sheet, 'Between accounts')).toBeNull()
  })

  it('says so when no money came in or went out in the period', async () => {
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })

    fireEvent.click(chartTab(sheet, 'In and out') as HTMLElement)

    expect(within(sheet).getByText('No money in or out in this period.')).toBeTruthy()
  })

  it('falls back to the balance when the Between accounts tab disappears for the new period', async () => {
    byName.transactionGroups = [...spending, ...moved]
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })
    fireEvent.click(chartTab(sheet, 'Between accounts') as HTMLElement)

    byName.transactionGroups = spending
    fireEvent.click(within(sheet).getByRole('radio', { name: '3 months' }))

    expect(chartTab(sheet, 'Between accounts')).toBeNull()
    expect(chartTab(sheet, 'Balance')?.getAttribute('aria-checked')).toBe('true')
    expect(within(sheet).getByLabelText('Balance over time')).toBeTruthy()
  })

  it('applies a new period to the chart being shown', async () => {
    byName.transactionGroups = spending
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })
    fireEvent.click(chartTab(sheet, 'In and out') as HTMLElement)
    expect(within(within(sheet).getByLabelText('Money in and out')).getAllByRole('button')).toHaveLength(12)

    fireEvent.click(within(sheet).getByRole('radio', { name: '3 months' }))

    expect(within(within(sheet).getByLabelText('Money in and out')).getAllByRole('button')).toHaveLength(3)
  })

  it('downloads the account’s statement for the chosen period, in the viewer zone', async () => {
    renderAt(`/accounts?accountSheet=${mainId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Main' })
    const statement = () => new URL(within(sheet).getByRole('link', { name: 'Download statement' }).getAttribute('href') ?? '', 'https://nabu.test')

    expect(statement().pathname).toBe(`/v1/accounts/${mainId}/statement.pdf`)
    expect(statement().searchParams.get('timezone')).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone)
    const twelveMonths = statement().searchParams.get('from')

    fireEvent.click(within(sheet).getByRole('radio', { name: '3 months' }))

    expect(statement().searchParams.get('from')).not.toBe(twelveMonths)
    expect(statement().searchParams.get('to')).toBe(reads.variables.balanceTrend?.at(-1) ? (reads.variables.balanceTrend.at(-1) as { to: string }).to : null)
  })

  it('offers no Balance tab, headline or balance read for an account whose bank only sends filler balances', async () => {
    byName.transactionGroups = [...spending, ...moved]
    renderAt(`/accounts?accountSheet=${cardId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Debit Card' })

    expect(chartTab(sheet, 'Balance')).toBeNull()
    expect(chartTab(sheet, 'In and out')).toBeTruthy()
    expect(chartTab(sheet, 'Between accounts')).toBeTruthy()
    expect(within(sheet).queryByText('No balance yet')).toBeNull()
    expect(sheet.querySelector('header')?.textContent).not.toMatch(/0[.,]00/)
    expect(reads.variables.balanceTrend).toBeUndefined()
  })

  it('falls back to the first chart when the chosen balance chart is not offered', async () => {
    byName.transactionGroups = spending
    renderAt(`/accounts?accountSheet=${cardId}`)
    const sheet = await screen.findByRole('dialog', { name: 'Debit Card' })

    expect(chartTab(sheet, 'In and out')?.getAttribute('aria-checked')).toBe('true')
    expect(within(sheet).getByLabelText('Money in and out')).toBeTruthy()
    expect(within(sheet).queryByLabelText('Balance over time')).toBeNull()
  })

  it('opens another account on its balance chart', async () => {
    const router = renderAt(`/accounts?accountSheet=${mainId}`)
    const main = await screen.findByRole('dialog', { name: 'Main' })
    fireEvent.click(chartTab(main, 'In and out') as HTMLElement)

    await router.navigate({ to: '/accounts', search: { accountSheet: savingsId } } as never)
    const savings = await screen.findByRole('dialog', { name: 'Savings' })

    expect(chartTab(savings, 'Balance')?.getAttribute('aria-checked')).toBe('true')
    expect(within(savings).getByLabelText('Balance over time')).toBeTruthy()
  })
})
