import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true, useReducedMotion: () => true }))

const signedOut = { setupStatus: { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }, viewer: null }

function stubSignedOutServer() {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      if (new URL(input, location.origin).pathname !== '/graphql') return Promise.resolve(new Response(null, { status: 204 }))
      return Promise.resolve(discoveryReply(init) ?? new Response(JSON.stringify(stampedBody({ data: signedOut })), { status: 200 }))
    }),
  )
}

async function renderAt(path: string) {
  window.history.replaceState(null, '', path)
  vi.resetModules()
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
  return router
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the public legal pages', () => {
  it('shows the terms to a signed-out visitor without sending them to sign in', async () => {
    stubSignedOutServer()
    const router = await renderAt('/terms')

    await screen.findByRole('heading', { level: 1, name: 'Terms' })
    expect(router.state.location.pathname).toBe('/terms')
    for (const heading of ['Open source', 'Who runs this copy', 'What nabu does', 'Your bank connection', 'No financial advice', 'No warranty', 'Using this copy', 'Changes']) {
      screen.getByRole('heading', { level: 2, name: heading })
    }
    screen.getByText(/It only reads\. It cannot move money, make payments, or change anything at your bank\./)
    expect(screen.getByRole('link', { name: 'source code' }).getAttribute('href')).toBe('https://github.com/eleven-am/nabu')
    expect(screen.getByRole('link', { name: 'Sign in' }).getAttribute('href')).toBe('/login')
    expect(screen.getAllByRole('link', { name: 'Terms' })[0]?.getAttribute('aria-current')).toBe('page')
    screen.getByText('nabu · built by Roy Ossai · open source under GPL v3')
  })

  it('shows the privacy page to a signed-out visitor with what nabu keeps and who else sees it', async () => {
    stubSignedOutServer()
    const router = await renderAt('/privacy')

    await screen.findByRole('heading', { level: 1, name: 'Privacy' })
    expect(router.state.location.pathname).toBe('/privacy')
    for (const heading of ['Who is responsible', 'What nabu keeps', 'Why', 'Who else sees it', 'How it is protected', 'How long', 'Your rights']) {
      screen.getByRole('heading', { level: 2, name: heading })
    }
    screen.getByText('nabu never asks for or stores your bank password. You sign in to your bank on your bank\'s own page.')
    screen.getByText('Bank data you connect')
    expect(screen.getByRole('rowheader', { name: 'Enable Banking' }).nextElementSibling?.textContent).toBe('Licensed provider that fetches your bank data with your consent, under PSD2.')
    const rows = screen.getAllByRole('rowheader').map((header) => header.textContent)
    expect(rows[rows.length - 1]).toBe('OpenDNS and Cloudflare')
    expect(screen.getByRole('rowheader', { name: 'OpenDNS and Cloudflare' }).nextElementSibling?.textContent).toBe(
      'Tell the server its own public address, so your bank can see that you, not a background job, asked for a sync. No user data is sent. Operators can turn this off.',
    )
    screen.getByText(/the software sends nothing home and has no analytics or trackers/)
  })

  it('lands the bank provider\'s /tos link on the terms', async () => {
    stubSignedOutServer()
    const router = await renderAt('/tos')

    await screen.findByRole('heading', { level: 1, name: 'Terms' })
    expect(router.state.location.pathname).toBe('/terms')
  })

  it('links the sign-in page to the terms and privacy pages', async () => {
    stubSignedOutServer()
    await renderAt('/login')

    await screen.findByRole('heading', { name: 'Sign in' })
    expect(screen.getByRole('link', { name: 'Terms' }).getAttribute('href')).toBe('/terms')
    expect(screen.getByRole('link', { name: 'Privacy' }).getAttribute('href')).toBe('/privacy')
  })
})
