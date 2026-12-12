import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { z } from 'zod'
import { RouterProvider } from '@tanstack/react-router'
import type { DecimalString, IsoDate, RecurringPayment, RecurringSeries, Uuid } from '@/lib/contract/types'
import { appRouterAt } from '@/testing/appRouter'
import { SheetHost } from '@/ui/SheetHost'
import { ledgerEvent } from '@/features/transactions/data/events.fixture'
import { seriesDetailOf } from '@/features/recurring/data/mappers'
import { Route as AppRoute } from './_app'

const eventId = '7d3f0c8e-1b2a-4c5d-8e9f-0a1b2c3d4e5f' as Uuid
const seriesId = '4b1e2f3a-5c6d-4e7f-8a9b-0c1d2e3f4a5b' as Uuid

const series: RecurringSeries = {
  id: seriesId,
  payeeKey: 'netflix',
  name: 'Netflix',
  currency: 'EUR',
  amount: '12.990' as DecimalString,
  frequency: 'monthly',
  pricing: 'fixed',
  standing: 'due',
  timing: 'upcoming',
  status: 'active',
  origin: 'detected',
  lastSeen: '2026-12-01' as IsoDate,
  occurrences: 3,
  priceChange: null,
  priceChangeRecent: false,
  nextExpected: '2027-01-01' as IsoDate,
  category: null,
  logo: null,
}

const reads = vi.hoisted(() => ({ byName: {} as Record<string, unknown>, event: null as unknown }))

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true }))
vi.mock('@/features/review/hooks/useMerchantAssignment', () => ({ useMerchantAssignment: () => ({ assignMerchant: () => Promise.resolve(), busy: false }) }))
vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string, variables: { seriesId?: string } | undefined, enabled = true) => {
    if (!enabled) return { isPending: true, isError: false, isSuccess: false, error: null, data: undefined }
    const data = name === 'recurringSeriesById' ? (variables?.seriesId === seriesId ? reads.byName[name] : null) : reads.byName[name]
    return { isPending: false, isError: false, isSuccess: true, isPlaceholderData: false, error: null, data }
  },
  useNabuEvent: (id: string | null) => ({ isPending: false, isError: false, isSuccess: true, isPlaceholderData: false, error: null, data: id === eventId ? reads.event : null }),
  useNabuPages: (name: string) => ({ items: { isPending: false, isError: false, error: null, data: reads.byName[name] ?? [] }, hasMore: false, loadingMore: false, loadMore: () => undefined }),
  useNabuEveryPage: (name: string) => ({ isPending: false, isError: false, error: null, data: reads.byName[name] ?? [], isPlaceholderData: false }),
  useNabuMutation: () => ({ mutateAsync: () => Promise.resolve(true), isPending: false }),
}))
vi.mock('@/features/payees/data/payee', () => ({
  payeeViewOf: ({ payeeKey }: { payeeKey: string }) => ({
    payeeKey,
    name: 'Netflix',
    logoUrl: null,
    website: null,
    category: { name: 'Subscriptions', color: 'olive' },
    categoryId: null,
    stats: null,
    series: [{ series: seriesDetailOf(series, '2026-12-10' as IsoDate), standing: 'Due' }],
    months: [],
    aliases: [],
    ownAccount: false,
  }),
}))

const payment: RecurringPayment = { id: 'p-1' as Uuid, date: '2026-12-01' as IsoDate, amount: '12.990' as DecimalString, currency: 'EUR', accountName: 'Main · 1234' }

function showData() {
  reads.event = ledgerEvent({ id: eventId, payeeKey: 'petshop', payeeName: 'Pet Shop' })
  reads.byName = {
    recurringSeriesById: series,
    recurringPayments: [payment],
    recurringSeriesOfEvent: null,
    categories: [],
    payeeSummary: { months: [] },
    bankCountries: [{ code: 'FR', name: 'France' }],
    banks: [],
  }
}

function routerAt(entry: string) {
  showData()
  return appRouterAt(
    entry,
    [
      { path: '/', component: () => <p>Overview</p> },
      { path: 'transactions', validateSearch: z.object({ merchant: z.string().optional() }), component: () => <p>Transactions</p> },
    ],
    SheetHost,
  )
}

function renderAt(entry: string) {
  const router = routerAt(entry)
  render(<RouterProvider router={router as never} />)
  return router
}

const sheets = [
  { sheet: 'transaction', search: `transactionSheet=${eventId}`, title: 'Pet Shop' },
  { sheet: 'recurring history', search: `recurringSheet=${seriesId}`, title: 'Netflix' },
  { sheet: 'connect', search: 'connectSheet=true', title: 'Connect a bank' },
  { sheet: 'settings', search: 'settingsSheet=apiKey', title: 'New API key' },
] as const

afterEach(async () => {
  cleanup()
})

describe('sheets in the address bar', () => {
  it.each(sheets)('shows the $sheet sheet when the page is loaded with it in the address', async ({ search, title }) => {
    renderAt(`/transactions?merchant=lid&${search}`)

    expect(await screen.findByRole('dialog', { name: title })).toBeTruthy()
    expect(screen.getByText('Transactions')).toBeTruthy()
  })

  it.each(sheets)('closes the $sheet sheet on Back', async ({ search, title }) => {
    const router = renderAt('/transactions?merchant=lid')
    await screen.findByText('Transactions')
    await act(() => router.navigate({ href: `/transactions?merchant=lid&${search}` }))
    await screen.findByRole('dialog', { name: title })

    await act(async () => {
      router.history.back()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    await waitFor(() => expect(screen.queryByRole('dialog', { name: title })).toBeNull())
    expect(router.state.location.search).toEqual({ merchant: 'lid' })
  })

  it.each(sheets)('closes the $sheet sheet on the page it is open on, keeping that page’s filters', async ({ search, title }) => {
    const router = renderAt(`/transactions?merchant=lid&${search}`)
    const dialog = await screen.findByRole('dialog', { name: title })

    fireEvent.keyDown(dialog, { key: 'Escape' })

    await waitFor(() => expect(screen.queryByRole('dialog', { name: title })).toBeNull())
    expect(router.state.location.pathname).toBe('/transactions')
    expect(router.state.location.search).toEqual({ merchant: 'lid' })
  })

  it('closes a recurring history opened from the payee sheet away from the recurring page, leaving the payee open', async () => {
    const router = renderAt('/transactions?payeeSheet=netflix')
    const payee = await screen.findByRole('dialog', { name: 'Netflix' })

    fireEvent.click(within(payee).getByRole('button', { name: /Monthly/ }))
    await waitFor(() => expect(screen.getAllByRole('dialog')).toHaveLength(2))
    expect(router.state.location.search).toEqual({ payeeSheet: 'netflix', recurringSheet: seriesId })

    const history = screen.getAllByRole('dialog')[1] as HTMLElement
    fireEvent.keyDown(history, { key: 'Escape' })

    await waitFor(() => expect(screen.getAllByRole('dialog')).toHaveLength(1))
    expect(router.state.location.pathname).toBe('/transactions')
    expect(router.state.location.search).toEqual({ payeeSheet: 'netflix' })
  })

  it('does not carry a recurring history opened from the payee sheet to the next page', async () => {
    const router = renderAt(`/transactions?payeeSheet=netflix&recurringSheet=${seriesId}`)
    await waitFor(() => expect(screen.getAllByRole('dialog')).toHaveLength(2))

    await act(() => router.navigate({ to: '/' }))

    await screen.findByText('Overview')
    expect(screen.queryAllByRole('dialog')).toHaveLength(0)
  })

  it('opening the payee from a transaction sheet replaces the transaction sheet instead of hiding the payee under it', async () => {
    const router = renderAt(`/transactions?transactionSheet=${eventId}`)
    const transaction = await screen.findByRole('dialog', { name: 'Pet Shop' })

    fireEvent.click(within(transaction).getByRole('link', { name: 'Everything with Pet Shop' }))

    await waitFor(() => expect(router.state.location.search).toEqual({ payeeSheet: 'petshop' }))
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Pet Shop' })).toBeNull())
  })

  it.each([
    { sheet: 'transaction', search: 'transactionSheet=0b5e9c1d-2f3a-4b5c-8d6e-7f8a9b0c1d2e' },
    { sheet: 'recurring history', search: 'recurringSheet=0b5e9c1d-2f3a-4b5c-8d6e-7f8a9b0c1d2e' },
    { sheet: 'settings', search: 'settingsSheet=0b5e9c1d-2f3a-4b5c-8d6e-7f8a9b0c1d2e' },
  ])('clears a $sheet sheet whose target no longer exists from the address, keeping the page', async ({ search }) => {
    const router = renderAt(`/transactions?merchant=lid&${search}`)

    await waitFor(() => expect(router.state.location.search).toEqual({ merchant: 'lid' }))
    expect(router.state.location.pathname).toBe('/transactions')
    expect(screen.queryAllByRole('dialog')).toHaveLength(0)
  })

  it('drops sheet values it does not recognise instead of failing the page', async () => {
    const search = AppRoute.options.validateSearch as unknown as { parse: (input: unknown) => unknown }

    expect(search.parse({ payeeSheet: '', transactionSheet: 'not-an-id', recurringSheet: 42, connectSheet: 'yes', settingsSheet: 'everything' })).toEqual({})
    expect(search.parse({ transactionSheet: eventId, settingsSheet: seriesId, connectSheet: true })).toEqual({ transactionSheet: eventId, settingsSheet: seriesId, connectSheet: true })

    renderAt('/transactions?settingsSheet=everything&transactionSheet=nope')
    await screen.findByText('Transactions')
    expect(screen.queryAllByRole('dialog')).toHaveLength(0)
  })
})
