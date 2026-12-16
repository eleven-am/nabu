import { QueryClientProvider } from '@tanstack/react-query'
import { GolemProvider } from '@eleven-am/golem-react'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { FormEvent, ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { AcknowledgingLiveSocket } from '@/testing/liveSocket'
import { golem, queryClient } from '@/lib/golem/client'
import { session } from '@/lib/session/session'
import { sheetAddressInMemory } from '@/testing/sheetAddress'
import { settingsSheet } from '../state/sheet'
import { useSettingsSheetViewModel } from './useSettingsSheetViewModel'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => () => Promise.resolve() }))

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={queryClient}>
    <GolemProvider client={golem}>{children}</GolemProvider>
  </QueryClientProvider>
)

const apiKey = { id: '22222222-2222-4222-8222-222222222222', name: 'laptop', prefix: 'nb_1', scope: 'read', createdAt: '2026-12-09T10:00:00Z', expiresAt: null, revokedAt: null }

function viewerOf(username: string) {
  return { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: { id: '11111111-1111-4111-8111-111111111111', username, role: 'admin', email: null } }
}

function stubServer() {
  let username = 'first'
  const pendingKeys: ((key: string) => void)[] = []
  const send = vi.fn((input: string, init?: RequestInit) => {
    const body = typeof init?.body === 'string' ? init.body : ''
    if (new URL(input, location.origin).pathname === '/v1/session') {
      if (init?.method === 'POST') username = (JSON.parse(body) as { username: string }).username
      return Promise.resolve(new Response(null, { status: 204 }))
    }
    if (body.includes('setMyEmail')) return new Promise<Response>(() => undefined)
    if (body.includes('createApiKey')) {
      return new Promise<Response>((resolve) => {
        pendingKeys.push((key) => resolve(new Response(JSON.stringify({ data: { createApiKey: { key, apiKey } } }), { status: 200 })))
      })
    }
    return Promise.resolve(new Response(JSON.stringify({ data: viewerOf(username) }), { status: 200 }))
  })
  vi.stubGlobal('fetch', withIncarnation(send))
  vi.stubGlobal('WebSocket', AcknowledgingLiveSocket)
  return {
    answerKey: (key: string) => pendingKeys.shift()?.(key),
    keyRequested: () => pendingKeys.length > 0,
  }
}

const submitEvent = { preventDefault: () => undefined } as FormEvent

function createKey(viewModel: () => ReturnType<typeof useSettingsSheetViewModel>) {
  act(() => {
    settingsSheet.follow('apiKey')
  })
  act(() => {
    viewModel().edit({ name: 'laptop' })
  })
  act(() => {
    viewModel().submit(submitEvent)
  })
}

beforeEach(() => {
  sheetAddressInMemory()
})

afterEach(async () => {
  vi.useRealTimers()
  await session.signOut()
  vi.unstubAllGlobals()
})

describe('one-time secrets', () => {
  it('cannot be dismissed while the key is being created, and reveals it once it arrives', async () => {
    const server = stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    expect(result.current.dismissible).toBe(true)
    createKey(() => result.current)
    await waitFor(() => expect(server.keyRequested()).toBe(true))
    expect(result.current.dismissible).toBe(false)

    act(() => server.answerKey('nb_1_kept_secret'))
    await waitFor(() => expect(result.current.secret).toBe('nb_1_kept_secret'))
    expect(result.current.dismissible).toBe(true)
  })
})

describe('pending saves', () => {
  it('cannot be dismissed while any save is in flight, so its completion never acts on another sheet', async () => {
    stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    act(() => {
      settingsSheet.follow('email')
    })
    act(() => {
      result.current.edit({ email: 'me@example.test' })
    })
    act(() => {
      result.current.submit(submitEvent)
    })
    await waitFor(() => expect(result.current.busy).toBe(true))
    expect(result.current.dismissible).toBe(false)
  })
})

describe('hung saves', () => {
  it('can be dismissed once a save has hung for thirty seconds, and its late result never acts on the next sheet', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    const server = stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    createKey(() => result.current)
    await waitFor(() => expect(server.keyRequested()).toBe(true))
    await waitFor(() => expect(result.current.dismissible).toBe(false))

    await act(() => vi.advanceTimersByTimeAsync(30_000))
    expect(result.current.dismissible).toBe(true)

    act(() => {
      result.current.close()
      settingsSheet.follow(null)
      settingsSheet.follow('email')
    })
    await act(async () => {
      server.answerKey('nb_1_late_secret')
      await vi.advanceTimersByTimeAsync(20)
    })
    expect(result.current.kind).toBe('email')
    expect(result.current.secret).toBeNull()
    expect(result.current.failure).toBeNull()
  })
})

describe('reopened sheets', () => {
  it('are never blocked by a request a closed sheet left hanging', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true })
    const server = stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    createKey(() => result.current)
    await waitFor(() => expect(server.keyRequested()).toBe(true))
    await act(() => vi.advanceTimersByTimeAsync(30_000))

    act(() => {
      result.current.close()
      settingsSheet.follow(null)
      settingsSheet.follow('apiKey')
    })

    expect(result.current.busy).toBe(false)
    expect(result.current.dismissible).toBe(true)
  })
})

describe('settings sheet across sessions', () => {
  it('forgets a revealed API key when the session expires, so the next user never sees it', async () => {
    const server = stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    createKey(() => result.current)
    await waitFor(() => expect(server.keyRequested()).toBe(true))
    act(() => server.answerKey('nb_1_first_secret'))
    await waitFor(() => expect(result.current.secret).toBe('nb_1_first_secret'))

    await act(() => session.expire())
    await act(() => session.signIn('second', 'correct horse battery'))

    expect(result.current.open).toBe(false)
    expect(result.current.secret).toBeNull()
  })

  it('drops an API key that arrives after the session that asked for it has ended', async () => {
    const server = stubServer()
    await session.signIn('first', 'correct horse battery')
    const { result } = renderHook(() => useSettingsSheetViewModel(), { wrapper })
    createKey(() => result.current)
    await waitFor(() => expect(server.keyRequested()).toBe(true))

    await act(() => session.expire())
    await act(() => session.signIn('second', 'correct horse battery'))
    act(() => {
      settingsSheet.follow('apiKey')
    })
    await act(async () => {
      server.answerKey('nb_1_first_secret')
      await new Promise((resolve) => setTimeout(resolve, 20))
    })

    expect(result.current.kind).toBe('apiKey')
    expect(result.current.secret).toBeNull()
    expect(result.current.failure).toBeNull()
  })
})
