import { renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DataError } from '@/lib/golem/failures'
import { ledgerEvent } from '../data/events.fixture'
import { useTransactionsViewModel } from './useTransactionsViewModel'

const reads = vi.hoisted(() => ({ feed: undefined as unknown, feedOptions: undefined as unknown, navigate: vi.fn() }))

vi.mock('@tanstack/react-router', () => {
  const history = { subscribe: () => () => undefined }
  return { getRouteApi: () => ({ useSearch: () => ({}), useNavigate: () => reads.navigate }), useRouter: () => ({ history }) }
})
vi.mock('@eleven-am/golem-react', () => ({ useGolemClient: () => ({}) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuPages: (_name: unknown, _variables: unknown, options: unknown) => {
    reads.feedOptions = options
    return { items: reads.feed, hasMore: (reads.feed as { hasNextPage: boolean }).hasNextPage, loadingMore: false, loadMore: vi.fn() }
  },
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
  useNabuQuery: () => ({ status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [] }),
}))
vi.mock('./useEventChooser', () => ({ useEventChooser: () => ({ choose: vi.fn(), prompt: null, picking: false }) }))

describe('transactions view', () => {
  it('lets the listed rows stand in across every filter change, since each row names its own payee, account and currency', () => {
    reads.feed = { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [], fetchNextPage: vi.fn(), isFetchingNextPage: false, hasNextPage: false }
    renderHook(() => useTransactionsViewModel())

    expect(reads.feedOptions).toEqual({ standsInWhileUnchanged: [] })
  })

  it('keeps the loaded rows and adds a notice when loading more fails', () => {
    reads.feed = {
      status: 'error',
      isSuccess: false,
      isPending: false,
      isError: true,
      isFetchNextPageError: true,
      error: new DataError({ kind: 'network' }),
      data: [ledgerEvent()],
      hasNextPage: true,
      isFetchingNextPage: false,
      fetchNextPage: vi.fn(),
    }
    const { result } = renderHook(() => useTransactionsViewModel())
    expect(result.current.months).toMatchObject({ state: 'ready', months: [{ days: [{ rows: [{ name: 'Lidl' }] }] }], refreshFailure: { kind: 'network' } })
    expect(result.current.hasMore).toBe(true)
  })

  it('shows an error when the first page fails', () => {
    reads.feed = { status: 'error', isSuccess: false, isPending: false, isError: true, error: new DataError({ kind: 'network' }), data: undefined, hasNextPage: false, isFetchingNextPage: false, fetchNextPage: vi.fn() }
    const { result } = renderHook(() => useTransactionsViewModel())
    expect(result.current.months).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('keeps the scroll position when filters change', () => {
    reads.feed = { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [], fetchNextPage: vi.fn(), isFetchingNextPage: false, hasNextPage: false }
    reads.navigate.mockClear()
    const { result } = renderHook(() => useTransactionsViewModel())

    result.current.setFilter('q', 'coffee')
    result.current.removeFilter(['q'])
    result.current.clearFilters()

    expect(reads.navigate).toHaveBeenCalledTimes(3)
    for (const [options] of reads.navigate.mock.calls) expect(options).toMatchObject({ resetScroll: false })
  })

  it('downloads the statement of every account for this month, in the viewer zone, when no period is filtered', () => {
    reads.feed = { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [], fetchNextPage: vi.fn(), isFetchingNextPage: false, hasNextPage: false }
    const { result } = renderHook(() => useTransactionsViewModel())

    const url = new URL(result.current.statementUrl, 'https://nabu.test')
    expect(url.pathname).toBe('/v1/statements/all.pdf')
    expect(url.searchParams.get('from')).toMatch(/^\d{4}-\d{2}-01$/)
    expect(url.searchParams.get('to')?.slice(0, 7)).toBe(url.searchParams.get('from')?.slice(0, 7))
    expect(url.searchParams.get('timezone')).toBe(Intl.DateTimeFormat().resolvedOptions().timeZone)
  })
})
