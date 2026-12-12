import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { RouterProvider } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { HistoryRun, IsoDateTime, SyncHistoryEntry, Uuid } from '@/lib/contract/types'
import { appRouterAt } from '@/testing/appRouter'
import { AccountsPage } from '@/features/accounts/components/AccountsPage'
import { syncHistorySheet } from '../state/historySheet'
import { SyncHistorySheet } from './SyncHistorySheet'

const reads = vi.hoisted(() => ({ history: [] as unknown[], hasMore: false, loadMore: vi.fn() }))

const at = (hour: number) => new Date(Date.UTC(2026, 11, 11, hour)).toISOString() as IsoDateTime

function run(id: string, hour: number, overrides: Partial<HistoryRun> = {}): HistoryRun {
  return {
    id: id as Uuid,
    trigger: 'scheduled',
    status: 'succeeded',
    requestedAt: at(hour),
    startedAt: at(hour),
    finishedAt: at(hour),
    accountsSynced: 1,
    accountsFailed: 0,
    transactionsIngested: 2,
    entriesSkipped: 0,
    errorCode: null,
    ...overrides,
  }
}

const single = (id: string, hour: number, overrides: Partial<HistoryRun> = {}): SyncHistoryEntry => ({ run: run(id, hour, overrides), runs: 1, from: at(hour), to: at(hour) })

const history: SyncHistoryEntry[] = [
  { run: run('fold', 20, { transactionsIngested: 0 }), runs: 3, from: at(14), to: at(20) },
  single('r6', 12, { trigger: 'manual' }),
  single('r5', 11),
  single('r4', 10),
  single('r3', 9),
  single('r2', 8, { status: 'failed', errorCode: 'bank_error', transactionsIngested: 0 }),
  single('r1', 7),
]

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string) => ({
    isPending: false,
    isError: false,
    isSuccess: true,
    isPlaceholderData: false,
    error: null,
    data: name === 'syncAvailability' ? { state: 'available', availableAt: null, lastSyncedAt: null } : null,
  }),
  useNabuPages: (name: string) => {
    const synced = name === 'syncHistory'
    return { items: { isPending: false, isError: false, error: null, data: synced ? reads.history : [] }, hasMore: synced && reads.hasMore, loadingMore: false, loadMore: synced ? reads.loadMore : vi.fn() }
  },
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
  useNabuMutation: () => ({ mutateAsync: () => Promise.resolve(true), isPending: false }),
}))

class VisibleAtOnce {
  constructor(private readonly onChange: (entries: { isIntersecting: boolean }[]) => void) {}
  observe() {
    this.onChange([{ isIntersecting: true }])
  }
  disconnect() {}
}

function renderAt(entry: string) {
  const router = appRouterAt(entry, [{ path: 'accounts', component: AccountsPage }], SyncHistorySheet)
  render(<RouterProvider router={router as never} />)
  return router
}

function pageHistory() {
  const heading = screen.getByRole('heading', { name: 'Sync history' })
  return within(heading.closest('section') as HTMLElement)
}

beforeEach(() => {
  syncHistorySheet.follow(false)
  reads.history = history
  reads.hasMore = false
  reads.loadMore.mockClear()
  vi.stubGlobal('IntersectionObserver', VisibleAtOnce)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the sync history', () => {
  it('shows the five newest entries on the Accounts page with a link to all syncs and no end label', async () => {
    renderAt('/accounts')

    await screen.findByText('3 syncs · nothing new')
    expect(pageHistory().getAllByRole('listitem')).toHaveLength(5)
    expect(pageHistory().getByRole('link', { name: 'All syncs' })).toBeTruthy()
    expect(screen.queryByText('That is every sync.')).toBeNull()
  })

  it('offers no link when the five entries are every sync', async () => {
    reads.history = history.slice(0, 5)
    renderAt('/accounts')

    await screen.findByText('3 syncs · nothing new')
    expect(screen.queryByRole('link', { name: 'All syncs' })).toBeNull()
  })

  it('offers the link when the server has more entries than the first page', async () => {
    reads.history = history.slice(0, 5)
    reads.hasMore = true
    renderAt('/accounts')

    expect(await screen.findByRole('link', { name: 'All syncs' })).toBeTruthy()
  })

  it('opens every entry in a sheet held in the address bar', async () => {
    const router = renderAt('/accounts')

    fireEvent.click(await screen.findByRole('link', { name: 'All syncs' }))

    const sheet = within(await screen.findByRole('dialog', { name: 'Sync history' }))
    expect(router.state.location.search).toEqual({ syncsSheet: true })
    expect(sheet.getAllByRole('listitem')).toHaveLength(7)
    expect(sheet.getByText('3 syncs · nothing new')).toBeTruthy()
    expect(sheet.getByText('bank error')).toBeTruthy()
    expect(sheet.getByText('That is every sync.')).toBeTruthy()
  })

  it('loads the next page of entries when the end of the sheet comes into view', async () => {
    reads.hasMore = true
    renderAt('/accounts?syncsSheet=true')

    await screen.findByRole('dialog', { name: 'Sync history' })
    expect(reads.loadMore).toHaveBeenCalled()
  })
})
