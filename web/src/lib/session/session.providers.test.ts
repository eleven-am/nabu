import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { discoveryReply, stampedBody } from '@/testing/incarnation'

const navigation = vi.hoisted(() => ({ leaveTo: vi.fn(), reloadPage: vi.fn() }))
vi.mock('./navigation', () => navigation)

const oidc = { needsAdmin: false, mailConfigured: true, authMode: 'oidc', signInUrl: 'https://nabu.example/v1/auth/oidc/start', signOutUrl: 'https://nabu.example/v1/auth/oidc/sign-out', providerName: 'Authentik' }
const proxy = { needsAdmin: false, mailConfigured: true, authMode: 'proxy', signInUrl: null, signOutUrl: 'https://auth.example/logout', providerName: null }
const proxyWithoutLogout = { ...proxy, signOutUrl: null }
const viewer = { id: '11111111-1111-4111-8111-111111111111', username: 'leo', role: 'admin', email: null }

const providerLocation = 'https://auth.example/end-session?client_id=nabu'

function stubServer(setupStatus: object) {
  const calls: string[] = []
  const server = { signedIn: true }
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const path = new URL(input, location.origin).pathname
      calls.push(`${init?.method ?? 'GET'} ${path}`)
      if (path === '/v1/auth/oidc/sign-out') return Promise.resolve(new Response(JSON.stringify({ location: providerLocation }), { status: 200 }))
      const body = stampedBody({ data: { setupStatus, viewer: server.signedIn ? viewer : null } })
      return Promise.resolve(discoveryReply(init) ?? new Response(JSON.stringify(body), { status: 200 }))
    }),
  )
  return { calls, server }
}

const opened: { dispose(): void }[] = []

async function signedInSession() {
  vi.resetModules()
  const { session } = await import('./session')
  opened.push(session)
  await session.resolve()
  return session
}

beforeEach(() => {
  window.sessionStorage.clear()
  navigation.leaveTo.mockReset()
  navigation.reloadPage.mockReset()
})

afterEach(() => {
  for (const session of opened.splice(0)) session.dispose()
  vi.unstubAllGlobals()
})

describe('signing out of a provider-managed session', () => {
  it('posts to nabu to end the session, then leaves for the location it returns', async () => {
    const { calls } = stubServer(oidc)
    const session = await signedInSession()

    const outcome = await session.signOut()

    expect(outcome).toBe('handedToProvider')
    expect(calls).toContain('POST /v1/auth/oidc/sign-out')
    expect(calls).not.toContain('DELETE /v1/session')
    expect(navigation.leaveTo).toHaveBeenCalledWith(providerLocation)
  })

  it('leaves for the gateway sign-out URL', async () => {
    stubServer(proxy)
    const session = await signedInSession()

    await session.signOut()

    expect(navigation.leaveTo).toHaveBeenCalledWith('https://auth.example/logout')
  })

  it('returns to the front page when the gateway has no sign-out URL', async () => {
    stubServer(proxyWithoutLogout)
    const session = await signedInSession()

    await session.signOut()

    expect(navigation.leaveTo).toHaveBeenCalledWith('/')
  })
})

describe('losing the gateway session', () => {
  it('reloads once so the gateway can sign the visitor in again, then ends the session instead of looping', async () => {
    const { server } = stubServer(proxy)
    const session = await signedInSession()
    server.signedIn = false

    await session.expire()
    expect(navigation.reloadPage).toHaveBeenCalledTimes(1)
    expect(session.current().status).toBe('signedIn')

    await session.expire()
    expect(navigation.reloadPage).toHaveBeenCalledTimes(1)
    expect(session.current().status).toBe('expired')
  })

  it('does not reload for a provider session that ends', async () => {
    const { server } = stubServer(oidc)
    const session = await signedInSession()
    server.signedIn = false

    await session.expire()

    expect(navigation.reloadPage).not.toHaveBeenCalled()
    expect(session.current().status).toBe('expired')
  })
})
