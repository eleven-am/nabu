import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true, useReducedMotion: () => true }))

const oidc = { needsAdmin: false, mailConfigured: true, authMode: 'oidc', signInUrl: 'https://nabu.example/v1/auth/oidc/start', signOutUrl: null, providerName: 'Authentik' }

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('returning from a refused provider sign-in', () => {
  it('explains the refusal on the sign-in page and clears the error from the address', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init?: RequestInit) => {
        const path = new URL(input, location.origin).pathname
        if (path !== '/graphql') return Promise.resolve(new Response(null, { status: 204 }))
        return Promise.resolve(discoveryReply(init) ?? new Response(JSON.stringify(stampedBody({ data: { setupStatus: oidc, viewer: null } })), { status: 200 }))
      }),
    )
    window.history.replaceState(null, '', '/?sso_error=access_refused')
    const { router } = await import('@/router')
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

    expect((await screen.findByRole('status')).textContent).toBe("Your account isn't allowed to use nabu. Ask the administrator to add you.")
    expect(router.state.location.searchStr).not.toContain('sso_error')
  })
})
