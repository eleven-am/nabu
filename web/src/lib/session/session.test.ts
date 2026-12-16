import { afterEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'
import { UnauthenticatedLiveSocket } from '@/testing/liveSocket'

const setupStatus = { needsAdmin: false, mailConfigured: true, authMode: 'builtin', signInUrl: null, signOutUrl: null, providerName: null }
const adminViewer = { setupStatus, viewer: { id: '11111111-1111-4111-8111-111111111111', username: 'leo', role: 'admin', email: null } }

type Handler = (init: RequestInit | undefined) => Response

function stubServer(routes: Record<string, Handler>) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const route = `${init?.method ?? 'GET'} ${new URL(input, location.origin).pathname}`
      const discovery = discoveryReply(init)
      if (discovery) return Promise.resolve(discovery)
      calls.push(route)
      const handler = routes[route]
      return Promise.resolve(handler ? handler(init) : new Response('{}', { status: 404 }))
    }),
  )
  return calls
}

const graphql = (body: object) => () => new Response(JSON.stringify(stampedBody(body)), { status: 200 })
const noContent = () => new Response(null, { status: 204 })

const opened: { dispose(): void }[] = []

async function freshSession() {
  vi.resetModules()
  const { session } = await import('./session')
  opened.push(session)
  return session
}

afterEach(() => {
  for (const session of opened.splice(0)) session.dispose()
  vi.unstubAllGlobals()
})

describe('session', () => {
  it('resolves a visitor without a viewer as signed out', async () => {
    stubServer({ 'POST /graphql': graphql({ data: { setupStatus, viewer: null } }) })
    const session = await freshSession()
    expect((await session.resolve()).status).toBe('signedOut')
  })

  it('treats an unauthenticated viewer query as signed out instead of failing the route', async () => {
    stubServer({ 'DELETE /v1/session': noContent, 'POST /graphql': graphql({ errors: [{ message: 'sign in', extensions: { code: 'UNAUTHENTICATED' } }] }) })
    const session = await freshSession()
    expect((await session.resolve()).status).toBe('signedOut')
  })

  it('marks the server unreachable on a network failure instead of treating the visitor as signed out', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    const session = await freshSession()
    expect((await session.resolve()).status).toBe('unreachable')
  })

  it('waits out a rate-limited session check for the server Retry-After before checking again', async () => {
    const calls = stubServer({ 'POST /graphql': () => new Response('too many requests', { status: 429, headers: { 'Retry-After': '6' } }) })
    const session = await freshSession()
    vi.useFakeTimers()
    try {
      expect((await session.resolve()).status).toBe('unreachable')
      expect(calls).toEqual(['POST /graphql'])
      expect((await session.resolve()).status).toBe('unreachable')
      expect(calls).toEqual(['POST /graphql'])
      await vi.advanceTimersByTimeAsync(5_999)
      expect(session.current().status).toBe('unreachable')
      await vi.advanceTimersByTimeAsync(1)
      expect(session.current().status).toBe('unknown')
    } finally {
      vi.useRealTimers()
    }
  })

  it('checks the server once when a preload and a navigation resolve the session together', async () => {
    const fetching = vi.fn().mockRejectedValue(new TypeError('Failed to fetch'))
    vi.stubGlobal('fetch', fetching)
    const session = await freshSession()
    vi.useFakeTimers()
    try {
      const [preload, navigation] = await Promise.all([session.resolve(), session.resolve()])
      expect([preload.status, navigation.status]).toEqual(['unreachable', 'unreachable'])
      expect(fetching.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === 'POST')).toHaveLength(1)
      await vi.advanceTimersByTimeAsync(999)
      expect(session.current().status).toBe('unreachable')
      await vi.advanceTimersByTimeAsync(1)
      expect(session.current().status).toBe('unknown')
    } finally {
      vi.useRealTimers()
    }
  })

  it('still fails the route on a server error that retrying cannot fix', async () => {
    stubServer({ 'POST /graphql': () => new Response('{}', { status: 403 }) })
    const session = await freshSession()
    await expect(session.resolve()).rejects.toThrow()
  })

  it('asks the server once for the setup status and the viewer, because anonymous requests are rate limited', async () => {
    const calls = stubServer({ 'POST /graphql': graphql({ data: { setupStatus, viewer: null } }) })
    const session = await freshSession()
    await session.resolve()
    expect(calls.filter((call) => call === 'POST /graphql')).toHaveLength(1)
  })

  it('clears a session cookie the server rejects and resolves as signed out instead of failing the route', async () => {
    let cookieCleared = false
    const calls = stubServer({
      'DELETE /v1/session': () => {
        cookieCleared = true
        return noContent()
      },
      'POST /graphql': () => (cookieCleared ? graphql({ data: { setupStatus, viewer: null } })() : new Response('unauthorized', { status: 401 })),
    })
    const session = await freshSession()
    expect((await session.resolve()).status).toBe('signedOut')
    expect(calls).toEqual(['POST /graphql', 'DELETE /v1/session', 'POST /graphql'])
  })

  it('gives the setup guard a bootstrap answer even when the cookie is stale', async () => {
    let cookieCleared = false
    stubServer({
      'DELETE /v1/session': () => {
        cookieCleared = true
        return noContent()
      },
      'POST /graphql': () => (cookieCleared ? graphql({ data: { setupStatus, viewer: null } })() : new Response('unauthorized', { status: 401 })),
    })
    vi.resetModules()
    const { loadBootstrap } = await import('@/lib/data/queries')
    expect((await loadBootstrap()).setup).toEqual(setupStatus)
  })

  it('clears a stale cookie and retries once when signing in', async () => {
    let attempts = 0
    const calls = stubServer({
      'POST /v1/session': () => (attempts++ === 0 ? new Response('unauthorized', { status: 401 }) : noContent()),
      'DELETE /v1/session': noContent,
      'POST /graphql': graphql({ data: adminViewer }),
    })
    const session = await freshSession()
    await session.signIn('leo', 'correct horse battery')
    expect(calls.slice(0, 3)).toEqual(['POST /v1/session', 'DELETE /v1/session', 'POST /v1/session'])
    expect(session.current().status).toBe('signedIn')
  })

  it('signs in over the session route, then reads the viewer', async () => {
    const calls = stubServer({ 'POST /v1/session': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    const session = await freshSession()
    await session.signIn('leo', 'correct horse battery')
    expect(calls.slice(0, 2)).toEqual(['POST /v1/session', 'POST /graphql'])
    expect(session.current()).toEqual({ status: 'signedIn', viewer: { username: 'leo', role: 'admin' } })
  })

  it('does not sign in, and shows the server wording, when the credentials are wrong', async () => {
    stubServer({
      'POST /v1/session': () => new Response(JSON.stringify({ code: 'BAD_USER_INPUT', reason: 'INVALID_CREDENTIALS', message: 'Username or password is incorrect.' }), { status: 401 }),
    })
    const session = await freshSession()
    await expect(session.signIn('leo', 'nope')).rejects.toMatchObject({ failure: { kind: 'input', reason: 'INVALID_CREDENTIALS' } })
    expect(session.current().status).toBe('unknown')
  })

  it('signs up with an invite and lands signed in', async () => {
    const calls = stubServer({ 'POST /v1/signup': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    const session = await freshSession()
    await session.signUp('a@example.test', 'leo', 'correct horse battery', 'invite-1')
    expect(calls[0]).toBe('POST /v1/signup')
    expect(session.current().status).toBe('signedIn')
  })

  it('signs out by deleting the cookie session and clearing cached data', async () => {
    const calls = stubServer({ 'POST /v1/session': noContent, 'DELETE /v1/session': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    const session = await freshSession()
    await session.signIn('leo', 'correct horse battery')
    await session.signOut()
    expect(calls).toContain('DELETE /v1/session')
    expect(session.current()).toEqual({ status: 'signedOut', viewer: null })
  })

  it('does not serve the signed-in viewer from the bootstrap cache after signing out', async () => {
    let signedOut = false
    const calls = stubServer({
      'POST /v1/session': noContent,
      'DELETE /v1/session': () => {
        signedOut = true
        return noContent()
      },
      'POST /graphql': () => graphql({ data: signedOut ? { setupStatus, viewer: null } : adminViewer })(),
    })
    const session = await freshSession()
    await session.signIn('leo', 'correct horse battery')
    await session.signOut()
    expect((await session.resolve()).status).toBe('signedOut')
    expect(calls.filter((call) => call === 'POST /graphql')).toHaveLength(2)
  })

  it('checks again instead of failing when signing in clears the cache under a session check still in flight', async () => {
    let signedIn = false
    stubServer({ 'POST /v1/session': noContent, 'POST /graphql': () => graphql({ data: signedIn ? adminViewer : { setupStatus, viewer: null } })() })
    const answered = globalThis.fetch as unknown as (input: string, init?: RequestInit) => Promise<Response>
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
      const reply = answered(input, init)
      return signedIn ? reply : new Promise<Response>((settle) => setTimeout(() => settle(reply), 30))
    })
    const session = await freshSession()
    const checking = session.resolve()
    await new Promise((settle) => setTimeout(settle, 5))

    signedIn = true
    await session.signIn('leo', 'correct horse battery')

    expect((await checking).status).toBe('signedIn')
  })

  it('marks an unauthorized response while signed in as an expired session', async () => {
    stubServer({ 'POST /v1/session': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    const session = await freshSession()
    await session.signIn('leo', 'correct horse battery')
    const { reportUnauthorized } = await import('@/lib/golem/unauthorized')
    reportUnauthorized()
    await vi.waitFor(() => expect(session.current().status).toBe('expired'))
  })

  it('ends the session as expired when any query is answered unauthenticated while signed in', async () => {
    let ended = false
    stubServer({ 'POST /v1/session': noContent, 'POST /graphql': () => (ended ? new Response('unauthenticated', { status: 401 }) : graphql({ data: adminViewer })()) })
    const session = await freshSession()
    const { golem } = await import('@/lib/golem/client')
    const { loadQuery } = await import('@/lib/data/queries')
    await session.signIn('leo', 'correct horse battery')
    ended = true

    await expect(loadQuery(golem, 'notificationPreferences', undefined, { retry: false })).rejects.toBeDefined()
    await vi.waitFor(() => expect(session.current().status).toBe('expired'))
  })

  it('ends the session as expired when the live connection is refused as unauthenticated', async () => {
    stubServer({ 'POST /v1/session': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    vi.stubGlobal('WebSocket', UnauthenticatedLiveSocket)
    const session = await freshSession()
    const { golem } = await import('@/lib/golem/client')
    await session.signIn('leo', 'correct horse battery')

    golem.transport.subscribe({ query: 'subscription { attentionChanges }' }, { onAck: () => undefined, onEvent: () => undefined, onInterrupted: () => undefined, onEnd: () => undefined })

    await vi.waitFor(() => expect(session.current().status).toBe('expired'))
  })

  it('ends the session in every other tab when one tab signs out or the session expires', async () => {
    stubServer({ 'POST /v1/session': noContent, 'DELETE /v1/session': noContent, 'POST /graphql': graphql({ data: adminViewer }) })
    const here = await freshSession()
    const otherTab = await freshSession()
    await here.signIn('leo', 'correct horse battery')
    await otherTab.signIn('leo', 'correct horse battery')

    await here.signOut()
    await vi.waitFor(() => expect(otherTab.current().status).toBe('signedOut'))

    await here.signIn('leo', 'correct horse battery')
    await otherTab.signIn('leo', 'correct horse battery')
    await here.expire()
    await vi.waitFor(() => expect(otherTab.current().status).toBe('expired'))
  })
})
