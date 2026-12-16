import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket } from '@/testing/liveSocket'
import { golem, queryClient } from '@/lib/golem/client'
import { session } from '@/lib/session/session'
import { FlowSection } from './FlowSection'

const routing = vi.hoisted(() => ({ search: {} as Record<string, unknown> }))

vi.mock('@tanstack/react-router', () => {
  const router = {
  getRouteApi: () => ({ useSearch: () => routing.search, useNavigate: () => vi.fn() }),
  useNavigate: () => vi.fn(),
  Link: ({ children }: { children: ReactNode }) => <a href="/transactions">{children}</a>,
}
  return { ...router, createLink: () => router.Link }
})
vi.mock('@/lib/clock/clock', () => ({ useNow: () => Date.UTC(2026, 11, 8) }))

interface Request {
  query: string
  variables: { by?: string; from?: string; currency?: string }
}

const totalsByMonth: Record<string, { received: string; spent: string }> = {
  '2026-11-01': { received: '7101.11', spent: '4101.22' },
  '2026-10-01': { received: '8202.33', spent: '5202.44' },
}

function stubServer() {
  let release: () => void = () => undefined
  const held = new Promise<void>((resolve) => {
    release = resolve
  })
  const dataOf = (request: Request) => {
    if (request.query.includes('flowTotals')) {
      const month = totalsByMonth[request.variables.from ?? '']
      const rows = request.variables.by === 'none' && month ? [{ bucket: null, direction: 'CRDT', total: month.received }, { bucket: null, direction: 'DBIT', total: month.spent }] : []
      return { flowTotals: rows }
    }
    if (request.query.includes('categoryTotals')) return { categoryTotals: { categories: [], coverage: null } }
    if (request.query.includes('activityStart')) return { activityStart: { month: '2026-01' } }
    if (request.query.includes('monthlyHistory')) return { monthlyHistory: [] }
    return { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }
  }
  const send = vi.fn(async (_input: string, init?: RequestInit) => {
    const sent = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as Partial<Request>
    const request: Request = { query: sent.query ?? '', variables: sent.variables ?? {} }
    if (request.variables.from === '2026-10-01' || request.variables.currency === 'USD') await held
    return new Response(JSON.stringify({ data: dataOf(request) }), { status: 200 })
  })
  vi.stubGlobal('fetch', withIncarnation(send))
  vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  return { release }
}

function holding(currency: string) {
  return { active: { currency, total: '0', accountsWithoutBalance: 0 }, others: [], currencies: ['EUR', 'USD'] }
}

function overview(currency = 'EUR') {
  return (
    <QueryClientProvider client={queryClient}>
      <GolemProvider client={golem}>
        <FlowSection selection={holding(currency) as never} />
      </GolemProvider>
    </QueryClientProvider>
  )
}

function shown(text: RegExp) {
  return text.test(document.body.textContent ?? '')
}

describe('stepping the Overview month', () => {
  beforeEach(() => {
    routing.search = { frame: 'month', period: '2026-11' }
  })

  afterEach(async () => {
    cleanup()
    await session.signOut()
    vi.unstubAllGlobals()
    queryClient.clear()
  })

  it('shows the skeleton on the first load, before any month has arrived', async () => {
    stubServer()
    await session.signIn('leo', 'correct horse battery')
    render(overview())

    expect(screen.getByLabelText('Loading')).toBeTruthy()
    await waitFor(() => expect(shown(/7,101/)).toBe(true))
  })

  it('keeps the previous month on screen, marked as updating, until the next month arrives', async () => {
    const server = stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { rerender } = render(overview())
    await waitFor(() => expect(shown(/7,101/)).toBe(true))

    routing.search = { frame: 'month', period: '2026-10' }
    rerender(overview())
    await new Promise((resolve) => setTimeout(resolve, 30))

    expect(screen.queryByLabelText('Loading')).toBeNull()
    expect(shown(/7,101/)).toBe(true)
    expect(screen.getByRole('group', { name: 'Period figures' }).getAttribute('aria-busy')).toBe('true')

    server.release()
    await waitFor(() => expect(shown(/8,202/)).toBe(true))
    expect(shown(/7,101/)).toBe(false)
    expect(screen.getByRole('group', { name: 'Period figures' }).getAttribute('aria-busy')).toBe('false')
  })

  it('does not show the previous currency figures as the new currency while it loads', async () => {
    const server = stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { rerender } = render(overview('EUR'))
    await waitFor(() => expect(shown(/7,101/)).toBe(true))

    rerender(overview('USD'))
    await new Promise((resolve) => setTimeout(resolve, 30))

    expect(shown(/7,101/)).toBe(false)
    expect(screen.getByLabelText('Loading')).toBeTruthy()

    server.release()
    await waitFor(() => expect(screen.queryByLabelText('Loading')).toBeNull())
  })
})
