import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { InertResizeObserver } from '@/testing/resizeObserver'
import { Route as transactionsFileRoute } from '@/routes/_app/transactions'
import { Pending } from '@/ui/Pending'
import { ledgerEvent } from '../data/events.fixture'

vi.mock('@eleven-am/golem-react', () => ({ useGolemClient: () => ({}) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuPages: () => ({
    items: { status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [ledgerEvent()], isPlaceholderData: false },
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
  }),
  useNabuEveryPage: () => ({ isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
  useNabuQuery: () => ({ status: 'success', isSuccess: true, isPending: false, isError: false, error: null, data: [], isPlaceholderData: false }),
}))
vi.mock('@/features/categories/SimilarPayeesOffer', () => ({ SimilarPayeesOffer: () => null }))
vi.mock('../hooks/useEventChooser', () => ({ useEventChooser: () => ({ choose: vi.fn(), prompt: null, picking: false }) }))

function transactionsRouter(history: ReturnType<typeof createMemoryHistory>) {
  const root = createRootRoute()
  const app = createRoute({ getParentRoute: () => root, id: '_app' })
  const home = createRoute({ getParentRoute: () => app, path: '/' })
  const options = transactionsFileRoute.options
  const transactions = createRoute({
    getParentRoute: () => app,
    path: 'transactions',
    validateSearch: options.validateSearch,
    loaderDeps: options.loaderDeps,
    loader: options.loader,
    component: options.component,
  } as never)
  const pages = vi.fn(() => new Promise<never>(() => undefined)).mockImplementationOnce(() => Promise.resolve() as never)
  const router = createRouter({
    routeTree: root.addChildren([app.addChildren([home, transactions])]),
    history,
    context: { prefetch: { pages, query: vi.fn() } },
    defaultPendingComponent: Pending,
    defaultPendingMs: 120,
  } as never)
  return router as unknown as { state: { location: { search: Record<string, unknown> } }; load: () => Promise<void> }
}

const pause = (ms: number) => act(() => new Promise((resolve) => setTimeout(resolve, ms)))

async function openTransactions(history = createMemoryHistory({ initialEntries: ['/transactions'] })) {
  const router = transactionsRouter(history)
  render(<RouterProvider router={router as never} />)
  await screen.findByLabelText('Search payees and descriptions', undefined, { timeout: 2000 })
  return router
}

function type(input: HTMLInputElement, text: string) {
  input.focus()
  fireEvent.change(input, { target: { value: text } })
  input.setSelectionRange(text.length, text.length)
}

describe('searching transactions', () => {
  beforeEach(() => vi.stubGlobal('ResizeObserver', InertResizeObserver))

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('keeps the page, the focus and the cursor while typing instead of showing the loading screen', async () => {
    await openTransactions()
    const input = screen.getByLabelText<HTMLInputElement>('Search payees and descriptions')

    type(input, 'li')
    await pause(50)
    type(input, 'lid')
    await pause(400)

    expect(screen.queryByText('nabu')).toBeNull()
    const still = screen.getByLabelText<HTMLInputElement>('Search payees and descriptions')
    expect(still).toBe(input)
    expect(document.activeElement).toBe(input)
    expect(input.value).toBe('lid')
    expect(input.selectionStart).toBe(3)
  })

  it('writes the search to the address bar once typing pauses', async () => {
    const router = await openTransactions()
    const input = screen.getByLabelText<HTMLInputElement>('Search payees and descriptions')

    type(input, 'lidl')
    await pause(100)
    expect(router.state.location.search.q).toBeUndefined()
    expect(screen.getByText('Searching…')).toBeTruthy()

    await pause(300)
    expect(router.state.location.search.q).toBe('lidl')
  })

  it('steps back through the date, merchant search and removed category before returning home', async () => {
    const history = createMemoryHistory({ initialEntries: ['/', '/transactions?category=none&from=2026-11-01&to=2026-11-30'] })
    const router = await openTransactions(history)
    const routerSearch = () => router.state.location.search

    fireEvent.click(screen.getByRole('button', { name: 'Remove filter: Uncategorised' }))
    await waitFor(() => expect(routerSearch().category).toBeUndefined())
    type(screen.getByLabelText<HTMLInputElement>('Search payees and descriptions'), 'pathe')
    await waitFor(() => expect(routerSearch().q).toBe('pathe'))
    const filters = screen.getByRole('button', { name: /Filters/ })
    fireEvent.click(filters)
    fireEvent.change(screen.getByLabelText('From'), { target: { value: '2026-11-02' } })
    await waitFor(() => expect(routerSearch().from).toBe('2026-11-02'))
    fireEvent.click(filters)

    await act(async () => history.back())
    expect(history.location.pathname).toBe('/transactions')
    expect(routerSearch()).toEqual({ from: '2026-11-01', to: '2026-11-30', q: 'pathe' })
    await act(async () => history.back())
    expect(routerSearch()).toEqual({ from: '2026-11-01', to: '2026-11-30' })
    await act(async () => history.back())
    expect(routerSearch()).toEqual({ category: 'none', from: '2026-11-01', to: '2026-11-30' })
    await act(async () => history.back())
    expect(history.location.pathname).toBe('/')
    await act(async () => history.forward())
    expect(routerSearch()).toEqual({ category: 'none', from: '2026-11-01', to: '2026-11-30' })
  })

  it('discards a pending search when Back restores the previous filters', async () => {
    const history = createMemoryHistory({ initialEntries: ['/transactions?category=none', '/transactions'] })
    const router = await openTransactions(history)
    const input = screen.getByLabelText<HTMLInputElement>('Search payees and descriptions')

    type(input, 'pathe')
    await act(async () => history.back())
    await pause(300)

    expect(input.value).toBe('')
    expect(router.state.location.search).toEqual({ category: 'none' })
  })

  it('takes a decimal amount typed with a point or a French comma', async () => {
    const router = await openTransactions()
    fireEvent.click(screen.getByRole('button', { name: /Filters/ }))
    const minimum = screen.getByLabelText<HTMLInputElement>('Minimum amount')
    const maximum = screen.getByLabelText<HTMLInputElement>('Maximum amount')

    type(minimum, '12')
    type(minimum, '12.')
    await pause(50)
    expect(minimum.value).toBe('12.')
    type(minimum, '12.5')
    type(maximum, '40,')
    type(maximum, '40,25')
    await pause(50)

    expect(minimum.value).toBe('12.5')
    expect(maximum.value).toBe('40,25')
    expect(router.state.location.search.min).toBe('12.5')
    expect(router.state.location.search.max).toBe('40.25')
  })
})
