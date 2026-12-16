import { DataError, failureFromResponse, failureOf } from './failures'

export async function request(method: 'GET' | 'POST' | 'DELETE', path: string, body?: object) {
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'content-type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new DataError({ kind: 'network' })
  }
  return { response, body: await readJson(response) }
}

async function readJson(response: Response): Promise<unknown> {
  try {
    return await response.json()
  } catch {
    return null
  }
}

async function send(method: 'POST' | 'DELETE', path: string, body?: object) {
  const { response, body: failure } = await request(method, path, body)
  if (!response.ok) throw new DataError(failureFromResponse(response.status, failure))
}

async function sendWithoutStaleCookie(path: string, body: object) {
  try {
    await send('POST', path, body)
  } catch (error) {
    if (failureOf(error).kind !== 'unauthorized') throw error
    await send('DELETE', '/v1/session')
    await send('POST', path, body)
  }
}

export function signIn(username: string, password: string) {
  return sendWithoutStaleCookie('/v1/session', { username, password })
}

export function signUp(email: string, username: string, password: string, inviteCode: string | null) {
  return sendWithoutStaleCookie('/v1/signup', { email, username, password, inviteCode: inviteCode ?? '' })
}

export function signOut() {
  return send('DELETE', '/v1/session')
}

export async function endProviderSession(signOutUrl: string): Promise<string> {
  const { response, body } = await request('POST', signOutUrl)
  if (!response.ok) throw new DataError(failureFromResponse(response.status, body))
  const location = (body as { location?: unknown } | null)?.location
  if (typeof location !== 'string' || location === '') throw new DataError({ kind: 'unknown' })
  return location
}
