import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useBankCallbackViewModel } from './useBankCallbackViewModel'

const search: { state?: string; code?: string } = {}
const visitor = { status: 'signedOut', viewer: null as { username: string } | null }

vi.mock('@tanstack/react-router', () => ({ getRouteApi: () => ({ useSearch: () => search }) }))
vi.mock('@/lib/session/session', () => ({ useSessionState: (select: (state: unknown) => unknown) => select(visitor) }))

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
}

function returnedAs(state: string, code: string) {
  search.state = state
  search.code = code
}

function signedInAs(username: string) {
  visitor.status = 'signedIn'
  visitor.viewer = { username }
}

afterEach(() => {
  vi.unstubAllGlobals()
  delete search.state
  delete search.code
  visitor.status = 'signedOut'
  visitor.viewer = null
})

describe('the bank callback page', () => {
  it('releases the pending connection when the bank returns a state without a code', async () => {
    search.state = 'state-1'
    signedInAs('alice')
    const refusal = { code: 'BAD_USER_INPUT', reason: 'CALLBACK_INCOMPLETE', message: 'The bank did not return to nabu with a finished connection.' }
    const fetchMock = vi.fn(() => Promise.resolve(new Response(JSON.stringify(refusal), { status: 400 })))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(fetchMock).toHaveBeenCalledWith('/v1/auth/callback', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ state: 'state-1' }) })
    expect(result.current.view).toEqual({ stage: 'incomplete' })
  })

  it('posts nothing when the bank returned neither a state nor a code', () => {
    signedInAs('alice')
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })

    expect(result.current.view).toEqual({ stage: 'incomplete' })
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('says the bank did not finish when it returned without a state and code', () => {
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })
    expect(result.current.view).toEqual({ stage: 'incomplete' })
  })

  it('asks a signed-out visitor to sign in and come back to this exact callback', () => {
    returnedAs('state&1', 'code#1')
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })

    const view = result.current.view
    if (view.stage !== 'signedOut') throw new Error(`stage ${view.stage}, want signedOut`)
    const href = new URL(view.signInHref, 'https://nabu.test')
    const returnTo = new URL(href.searchParams.get('redirect') ?? '', 'https://nabu.test')
    expect(href.pathname).toBe('/login')
    expect(returnTo.pathname).toBe('/bank-callback')
    expect(returnTo.searchParams.get('state')).toBe('state&1')
    expect(returnTo.searchParams.get('code')).toBe('code#1')
  })

  it('finishes the connection for the signed-in user only when asked', async () => {
    returnedAs('state-1', 'code-1')
    signedInAs('alice')
    const fetchMock = vi.fn(() => Promise.resolve(new Response(null, { status: 204 })))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })
    expect(result.current.view).toEqual({ stage: 'ready', username: 'alice', finishing: false, error: null })
    expect(fetchMock).not.toHaveBeenCalled()

    act(() => result.current.finish())

    await waitFor(() => expect(result.current.view.stage).toBe('connected'))
    expect(fetchMock).toHaveBeenCalledWith('/v1/auth/callback', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ state: 'state-1', code: 'code-1' }) })
  })

  it('shows the server wording when the connection belongs to another account', async () => {
    returnedAs('state-1', 'code-1')
    signedInAs('alice')
    const refusal = { code: 'BAD_USER_INPUT', reason: 'CONNECTION_OF_ANOTHER_USER', message: 'This bank connection was started from another nabu account, so it was not added to yours.' }
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify(refusal), { status: 403 }))))
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })

    act(() => result.current.finish())

    await waitFor(() => expect(result.current.view).toMatchObject({ stage: 'ready', error: refusal.message }))
  })

  it('goes back to asking for a sign-in when the session lapsed before finishing', async () => {
    returnedAs('state-1', 'code-1')
    signedInAs('alice')
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response('unauthenticated', { status: 401 }))))
    const { result } = renderHook(() => useBankCallbackViewModel(), { wrapper })

    act(() => result.current.finish())

    await waitFor(() => expect(result.current.view.stage).toBe('signedOut'))
  })
})
