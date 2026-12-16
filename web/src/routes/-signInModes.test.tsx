import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true, useReducedMotion: () => true }))

const navigation = vi.hoisted(() => ({ leaveTo: vi.fn(), reloadPage: vi.fn() }))
vi.mock('@/lib/session/navigation', () => navigation)

const oidc = { needsAdmin: false, mailConfigured: true, authMode: 'oidc', signInUrl: 'https://nabu.example/v1/auth/oidc/start', signOutUrl: 'https://nabu.example/v1/auth/oidc/sign-out', providerName: 'Authentik' }
const proxy = { needsAdmin: false, mailConfigured: true, authMode: 'proxy', signInUrl: null, signOutUrl: 'https://auth.example/logout', providerName: null }
const viewer = { id: '11111111-1111-4111-8111-111111111111', username: 'leo', role: 'admin', email: null }

const answer = (data: object) => new Response(JSON.stringify(stampedBody({ data })), { status: 200 })

function stubServer(setupStatus: object, signedIn: boolean) {
  const calls: string[] = []
  const server = { signedIn }
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const path = new URL(input, location.origin).pathname
      calls.push(`${init?.method ?? 'GET'} ${path}`)
      if (path !== '/graphql') return Promise.resolve(new Response(null, { status: 204 }))
      return Promise.resolve(discoveryReply(init) ?? answer({ setupStatus, viewer: server.signedIn ? viewer : null }))
    }),
  )
  return { calls, server }
}

async function openAt(path: string) {
  vi.resetModules()
  window.history.replaceState(null, '', path)
  const { router } = await import('@/router')
  return router
}

async function renderAt(path: string) {
  const router = await openAt(path)
  const { RouterProvider } = await import('@tanstack/react-router')
  const { QueryClientProvider } = await import('@tanstack/react-query')
  const { GolemProvider } = await import('@eleven-am/golem-react')
  const { golem, queryClient } = await import('@/lib/golem/client')
  render(
    <QueryClientProvider client={queryClient}>
      <GolemProvider client={golem}>
        <RouterProvider router={router} />
      </GolemProvider>
    </QueryClientProvider>,
  )
  return router
}

beforeEach(() => {
  window.sessionStorage.clear()
  navigation.leaveTo.mockReset()
  navigation.reloadPage.mockReset()
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('signing in with an identity provider', () => {
  it('offers one button named after the provider and no password form, sign-up or invite link', async () => {
    stubServer(oidc, false)
    await renderAt('/transactions')

    await screen.findByRole('button', { name: 'Sign in with Authentik' })
    expect(screen.queryByLabelText(/password/i)).toBeNull()
    expect(screen.queryByLabelText(/username/i)).toBeNull()
    expect(screen.queryByText('Have an invite?')).toBeNull()
  })

  it('starts the provider sign-in by leaving for the start URL', async () => {
    stubServer(oidc, false)
    await renderAt('/login')

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in with Authentik' }))

    expect(navigation.leaveTo).toHaveBeenCalledWith('https://nabu.example/v1/auth/oidc/start')
  })

  it('sends the sign-up page back to sign-in', async () => {
    stubServer(oidc, false)
    const router = await renderAt('/signup')

    await screen.findByRole('button', { name: 'Sign in with Authentik' })
    expect(router.state.location.pathname).toBe('/login')
  })
})

describe('signing in behind a gateway', () => {
  it('reloads once so the gateway can send the visitor to sign in', async () => {
    stubServer(proxy, false)
    await renderAt('/transactions')

    await waitFor(() => expect(navigation.reloadPage).toHaveBeenCalledTimes(1))
    expect(screen.queryByLabelText(/password/i)).toBeNull()
  })

  it('stops reloading and says so when a reload did not bring the session back', async () => {
    window.sessionStorage.setItem('nabu-gate-reload-attempted', '1')
    stubServer(proxy, false)
    await renderAt('/transactions')

    await screen.findByText('Reload to sign in again.')
    expect(navigation.reloadPage).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Reload' }))
    expect(navigation.reloadPage).toHaveBeenCalledTimes(1)
  })

  it('treats a refused bootstrap request as a lost gateway session: reloads once, then shows the signed-out page', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init?: RequestInit) => {
        const path = new URL(input, location.origin).pathname
        if (path !== '/graphql') return Promise.resolve(new Response('{}', { status: 401 }))
        return Promise.resolve(discoveryReply(init) ?? new Response('{}', { status: 401 }))
      }),
    )
    await renderAt('/transactions')

    await screen.findByText('Reload to sign in again.')
    expect(navigation.reloadPage).toHaveBeenCalledTimes(1)
    expect(screen.queryByLabelText(/password/i)).toBeNull()
  })
})
