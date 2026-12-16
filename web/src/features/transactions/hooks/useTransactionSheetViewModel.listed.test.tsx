import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { act, cleanup, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { golem, queryClient } from '@/lib/golem/client'
import { session } from '@/lib/session/session'
import { plannedPages } from '@/lib/data/queries'
import { withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket } from '@/testing/liveSocket'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { transactionSheet } from '../state/sheet'
import { useTransactionSheetViewModel } from './useTransactionSheetViewModel'

vi.mock('@tanstack/react-router', () => ({ useRouterState: ({ select }: { select: (state: unknown) => unknown }) => select({ location: { pathname: '/transactions', search: {} } }) }))

const eventId = '7d3f0c8e-1b2a-4c5d-8e9f-0a1b2c3d4e5f' as Uuid

const listed = {
  id: eventId,
  kind: 'purchase',
  moveKind: 'none',
  date: '2026-12-01',
  amount: '12.340',
  currency: 'EUR',
  direction: 'DBIT',
  accountID: 'a1',
  accountName: 'Main',
  faceRecordID: 'r1',
  counterAccountID: null,
  counterAccountName: null,
  counterLabel: '',
  counterAmount: null,
  counterCurrency: null,
  payeeKey: 'lidl',
  payeeName: 'Lidl',
  categoryReason: 'cardCategory',
  groupedBy: 'none',
  doubt: 'none',
  status: 'booked',
  category: null,
  logo: null,
  payeeMerge: null,
  recurringOffer: { canMark: false, trackSeparately: null },
  description: 'LIDL',
  _count: { records: 1 },
}

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>
    <GolemProvider client={golem}>{children}</GolemProvider>
  </QueryClientProvider>
)

function stubServerThatNeverAnswersReads() {
  const send = vi.fn((input: string, init?: RequestInit) => {
    if (new URL(input, location.origin).pathname === '/v1/session') return Promise.resolve(new Response(null, { status: 204 }))
    const body = typeof init?.body === 'string' ? init.body : ''
    if (body.includes('Viewer')) return Promise.resolve(new Response(JSON.stringify({ data: { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: '11111111-1111-4111-8111-111111111111', username: 'alice', role: 'admin', email: null } } }), { status: 200 }))
    return new Promise<Response>(() => undefined)
  })
  vi.stubGlobal('fetch', withIncarnation(send))
  vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
}

function listOnTheTransactionsPage() {
  const { options } = plannedPages(golem, 'transactions', { filter: {}, take: 60 })
  queryClient.setQueryData(options.queryKey, { pages: [{ transactionFeed: { items: [listed] } }], pageParams: [options.initialPageParam] })
}

beforeEach(() => {
  sheetAddressInMemory()
})

afterEach(async () => {
  cleanup()
  transactionSheet.follow(null)
  await session.signOut()
  vi.unstubAllGlobals()
})

describe('opening a transaction from a list', () => {
  it('shows the sheet with the row that was clicked in the same render, before the read by id answers', async () => {
    stubServerThatNeverAnswersReads()
    await session.signIn('alice', 'correct horse battery')
    listOnTheTransactionsPage()
    const { result } = renderHook(() => useTransactionSheetViewModel(), { wrapper })

    act(() => transactionSheet.open(eventId))

    expect(result.current.open).toBe(true)
    expect(result.current.row?.name).toBe('Lidl')
  })
})
