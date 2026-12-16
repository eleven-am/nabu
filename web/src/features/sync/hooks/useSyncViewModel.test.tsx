import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket } from '@/testing/liveSocket'
import { golem, queryClient } from '@/lib/golem/client'
import { session } from '@/lib/session/session'
import { useSyncViewModel } from './useSyncViewModel'

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>
    <GolemProvider client={golem}>{children}</GolemProvider>
  </QueryClientProvider>
)

const cooldown = 90_000
const viewer = { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: 'u1', username: 'leo', role: 'admin', email: null } }

const lastSyncedAt = new Date(Date.now() - 3 * 3_600_000).toISOString()

function stubServer() {
  const availableAt = new Date(Date.now() + cooldown).toISOString()
  const availabilityReads: string[] = []
  const historyReads: string[] = []
  const send = vi.fn((_input: string, init?: RequestInit) => {
    const body = String(init?.body ?? '')
    if (body.includes('syncAvailability')) {
      const answer = Date.now() >= Date.parse(availableAt) ? { state: 'available', availableAt: null, lastSyncedAt } : { state: 'cooldown', availableAt, lastSyncedAt }
      availabilityReads.push(answer.state)
      return Promise.resolve(new Response(JSON.stringify({ data: { syncAvailability: answer } }), { status: 200 }))
    }
    if (body.includes('syncHistory')) {
      historyReads.push(body)
      return Promise.resolve(new Response(JSON.stringify({ data: { syncHistory: { items: [], _golemNext: null } } }), { status: 200 }))
    }
    return Promise.resolve(new Response(JSON.stringify({ data: viewer }), { status: 200 }))
  })
  vi.stubGlobal('fetch', withIncarnation(send))
  vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  return { availabilityReads, historyReads }
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
})

afterEach(async () => {
  await session.signOut()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('sync availability', () => {
  it('asks the server again when the cooldown ends, so the sync button becomes available', async () => {
    const { availabilityReads } = stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useSyncViewModel(), { wrapper })
    await vi.waitFor(() => expect(result.current.status).toMatchObject({ state: 'ready', availability: { kind: 'waiting', sentence: 'Next sync in' } }))

    await act(() => vi.advanceTimersByTimeAsync(cooldown + 1_000))

    await vi.waitFor(() => expect(result.current.status).toMatchObject({ state: 'ready', availability: { kind: 'available' } }))
    expect(availabilityReads).toEqual(['cooldown', 'available'])
  })

  it('names the last sync the server reports, without reading the sync history', async () => {
    const { historyReads } = stubServer()
    await session.signIn('leo', 'correct horse battery')
    const { result } = renderHook(() => useSyncViewModel(), { wrapper })

    await vi.waitFor(() => expect(result.current.status).toMatchObject({ state: 'ready', last: 'Last synced 3 hours ago' }))
    expect(historyReads).toEqual([])
  })
})
