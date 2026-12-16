import { afterEach, describe, expect, it, vi } from 'vitest'
import { DataError } from './failures'
import { endProviderSession, signIn, signOut, signUp } from './sessionHttp'

function respond(status: number, body?: unknown) {
  return new Response(body === undefined ? null : JSON.stringify(body), { status })
}

function stubFetch(response: Response) {
  const fetchMock = vi.fn().mockResolvedValue(response)
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('session HTTP', () => {
  it('posts credentials as JSON to the session route', async () => {
    const fetchMock = stubFetch(respond(204))
    await signIn('leo', 'correct horse battery')
    expect(fetchMock).toHaveBeenCalledWith('/v1/session', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ username: 'leo', password: 'correct horse battery' }),
    })
  })

  it('sends a missing invite code as an empty string, as the signup route expects', async () => {
    const fetchMock = stubFetch(respond(204))
    await signUp('a@example.test', 'leo', 'correct horse battery', null)
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({ email: 'a@example.test', username: 'leo', password: 'correct horse battery', inviteCode: '' })
  })

  it('deletes the session without a body', async () => {
    const fetchMock = stubFetch(respond(204))
    await signOut()
    expect(fetchMock).toHaveBeenCalledWith('/v1/session', { method: 'DELETE', headers: undefined, body: undefined })
  })

  it('posts to the provider sign-out route and returns the location to leave for', async () => {
    const fetchMock = stubFetch(respond(200, { location: 'https://idp.test/end' }))
    await expect(endProviderSession('/v1/auth/oidc/sign-out')).resolves.toBe('https://idp.test/end')
    expect(fetchMock).toHaveBeenCalledWith('/v1/auth/oidc/sign-out', { method: 'POST', headers: undefined, body: undefined })
  })

  it('refuses a provider sign-out answer without a location', async () => {
    stubFetch(respond(200, {}))
    await expect(endProviderSession('/v1/auth/oidc/sign-out')).rejects.toBeInstanceOf(DataError)
  })

  it('shows wrong credentials as an input failure, not as an expired session', async () => {
    stubFetch(respond(401, { code: 'BAD_USER_INPUT', reason: 'INVALID_CREDENTIALS', message: 'Username or password is incorrect.' }))
    await expect(signIn('leo', 'nope')).rejects.toMatchObject({ failure: { kind: 'input', reason: 'INVALID_CREDENTIALS', message: 'Username or password is incorrect.' } })
  })

  it('reports an unreachable server as a network failure', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')))
    await expect(signIn('leo', 'secret')).rejects.toEqual(new DataError({ kind: 'network' }))
  })

  it('never surfaces the text of an internal error', async () => {
    stubFetch(respond(500, { code: 'INTERNAL', message: 'internal error' }))
    await expect(signOut()).rejects.toMatchObject({ failure: { kind: 'unknown' } })
  })
})
