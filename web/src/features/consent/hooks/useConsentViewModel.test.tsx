import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { consentChoice } from '../state/choice'
import { useConsentViewModel } from './useConsentViewModel'

const search = { request: 'handle' }

vi.mock('@tanstack/react-router', () => ({ getRouteApi: () => ({ useSearch: () => search }) }))

const requestView = { client: { name: 'Claude', kind: 'dynamic' }, redirectHost: 'claude.ai', requestedScope: 'read', expiresAt: '2026-12-05T12:00:00Z' }

function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
}

afterEach(() => {
  vi.unstubAllGlobals()
  consentChoice.reset()
  search.request = 'handle'
})

describe('consent view model', () => {
  it('loads the consent request for a visitor, because that page is reachable signed out', async () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify(requestView), { status: 200 }))))
    const { result } = renderHook(() => useConsentViewModel(), { wrapper })
    await waitFor(() => expect(result.current.view.state).toBe('ready'))
    expect(result.current.signedIn).toBe(false)
    expect(result.current.view).toMatchObject({ request: { clientName: 'Claude' }, scope: 'read' })
  })

  it('says the request expired when the server no longer knows it', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: string, init?: RequestInit) => Promise.resolve(init?.method === 'POST' ? new Response(null, { status: 404 }) : new Response(JSON.stringify(requestView), { status: 200 }))),
    )
    const { result } = renderHook(() => useConsentViewModel(), { wrapper })
    await waitFor(() => expect(result.current.view.state).toBe('ready'))

    await act(() => result.current.approve())

    expect(result.current.error).toBe('This request has expired. Start again from the app.')
  })

  it('returns a signed-out visitor to this exact request, however its handle is spelled', () => {
    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify(requestView), { status: 200 }))))
    search.request = 'a&b#c'
    const { result } = renderHook(() => useConsentViewModel(), { wrapper })

    const returnTo = new URL(result.current.signInHref, 'https://nabu.test').searchParams.get('redirect') ?? ''

    expect(new URL(returnTo, 'https://nabu.test').searchParams.get('request')).toBe('a&b#c')
  })
})
