import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'

vi.mock('@/ui/motion/reducedMotion', () => ({ prefersReducedMotion: () => true, useReducedMotion: () => true }))

const setupStatus = { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }
const signedOut = { setupStatus, viewer: null }
const signedIn = { setupStatus, viewer: { id: '11111111-1111-4111-8111-111111111111', username: 'leo', role: 'admin', email: null } }

type Reply = (query: string) => Response

const answer = (data: object) => new Response(JSON.stringify(stampedBody({ data })), { status: 200 })
const rateLimited = () => new Response('too many requests', { status: 429, headers: { 'Retry-After': '1' } })

function stubServer(reply: Reply) {
  const graphql: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const path = new URL(input, location.origin).pathname
      if (path !== '/graphql') return Promise.resolve(new Response(null, { status: 204 }))
      const body = typeof init?.body === 'string' ? init.body : '{}'
      const query = String((JSON.parse(body) as { query?: string }).query ?? '')
      graphql.push(query === '' ? 'discovery' : query)
      return Promise.resolve(discoveryReply(init) ?? reply(query))
    }),
  )
  return graphql
}

function bootstrapReplies(...replies: [() => Response, ...Array<() => Response>]): Reply {
  const pending = [...replies]
  const last = replies[replies.length - 1] ?? replies[0]
  return (query) => {
    if (!query.includes('query Bootstrap')) return answer({})
    return (pending.shift() ?? last)()
  }
}

async function openAt(path: string) {
  window.history.replaceState(null, '', path)
  vi.resetModules()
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

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('the protected route guard', () => {
  it('shows the sign-in page with a retrying notice, never the protected page, while the session check is rate limited', async () => {
    stubServer(bootstrapReplies(rateLimited, () => answer(signedOut)))
    const router = await renderAt('/transactions')

    expect((await screen.findByRole('status')).textContent).toBe("Can't reach nabu right now — retrying.")
    expect(router.state.location.pathname).toBe('/login')
    expect(router.state.location.search).toEqual({ redirect: '/transactions' })
    expect(screen.queryByRole('navigation', { name: 'Main' })).toBeNull()

    await waitFor(() => expect(screen.queryByRole('status')).toBeNull(), { timeout: 3_000 })
    expect(router.state.location.pathname).toBe('/login')
    screen.getByRole('heading', { name: 'Sign in' })
  })

  it('opens the protected page once the retried session check finds a session', async () => {
    stubServer(bootstrapReplies(rateLimited, () => answer(signedIn)))
    const router = await openAt('/transactions')
    await router.load()
    expect(router.state.location.pathname).toBe('/login')

    await waitFor(() => expect(router.state.location.pathname).toBe('/transactions'), { timeout: 3_000 })
  })

  it('reaches the sign-in page from a protected route with at most two anonymous requests', async () => {
    const graphql = stubServer(bootstrapReplies(() => answer(signedOut)))
    const router = await renderAt('/transactions')

    await screen.findByRole('heading', { name: 'Sign in' })
    await new Promise((settle) => setTimeout(settle, 50))
    expect(router.state.location.pathname).toBe('/login')
    expect(graphql.length).toBeLessThanOrEqual(2)
  })

  it('signs out from a protected page to the sign-in page, never the error page, while the anonymous session check is still loading', async () => {
    let cookie = true
    stubServer((query) => {
      if (!query.includes('query Bootstrap')) return answer({})
      return cookie ? answer(signedIn) : answer(signedOut)
    })
    const slowFetch = globalThis.fetch as unknown as (input: string, init?: RequestInit) => Promise<Response>
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      const reply = slowFetch(input, init)
      return cookie ? reply : new Promise<Response>((settle) => setTimeout(() => settle(reply), 30))
    })
    const router = await openAt('/transactions')
    await router.load()
    expect(router.state.location.pathname).toBe('/transactions')
    const { session } = await import('@/lib/session/session')

    cookie = false
    await session.signOut()

    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    await waitFor(() => expect(router.state.status).toBe('idle'))
    expect(router.state.matches.filter((match) => match.status === 'error').map((match) => match.routeId)).toEqual([])
  })

  it('signs out and reaches the sign-in page from a protected route with at most two anonymous requests', async () => {
    let cookie = false
    const graphql = stubServer((query) => (query.includes('query Bootstrap') ? answer(cookie ? signedIn : signedOut) : answer({})))
    const router = await openAt('/login')
    const { session } = await import('@/lib/session/session')
    cookie = true
    await session.signIn('leo', 'correct horse battery')
    const beforeSignOut = graphql.length

    cookie = false
    await session.signOut()
    await router.navigate({ to: '/transactions' })

    expect(router.state.location.pathname).toBe('/login')
    expect(graphql.length - beforeSignOut).toBeLessThanOrEqual(2)
  })

  it('drops a sign-in return target that would leave nabu', async () => {
    stubServer(bootstrapReplies(() => answer(signedOut)))
    for (const target of ['//evil.example/path', '/\\evil.example']) {
      cleanup()
      const router = await renderAt(`/login?redirect=${encodeURIComponent(target)}`)

      await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
      expect(router.state.location.search).toEqual({})
    }
  })
})
