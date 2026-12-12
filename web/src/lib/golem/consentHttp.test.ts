import { afterEach, describe, expect, it, vi } from 'vitest'
import { consentRequest, decideConsent } from './consentHttp'

const requestView = { client: { name: 'Claude', kind: 'metadata_document', host: 'claude.ai' }, redirectHost: 'claude.ai', requestedScope: 'read_write', expiresAt: '2026-12-05T12:00:00Z' }

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status })
}

afterEach(() => vi.unstubAllGlobals())

describe('consent HTTP', () => {
  it('maps the request view to the consent contract', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json(200, requestView)))
    expect(await consentRequest('handle 1')).toEqual({ clientName: 'Claude', clientKind: 'metadata_document', redirectHost: 'claude.ai', requestedScope: 'read_write', expiresAt: '2026-12-05T12:00:00Z' })
    expect(vi.mocked(fetch)).toHaveBeenCalledWith('/oauth/consent/request?request=handle%201', { method: 'GET', headers: undefined, body: undefined })
  })

  it('posts only the request, the decision and the chosen scope, since the signed-in own-origin session is the proof', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(json(200, { redirect: 'https://claude.ai/cb?code=abc' }))
    vi.stubGlobal('fetch', fetchMock)
    expect(await decideConsent('handle', true, 'read')).toEqual({ redirectTo: 'https://claude.ai/cb?code=abc' })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/oauth/consent')
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body)).toEqual({ request: 'handle', decision: 'approve', scope: 'read' })
  })

  it('sends a denial as a deny decision', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(json(200, { redirect: 'https://claude.ai/cb?error=access_denied' }))
    vi.stubGlobal('fetch', fetchMock)
    await decideConsent('handle', false, 'read')
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1].body).decision).toBe('deny')
  })

  it('words an expired request for the page instead of passing the code through', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json(400, { reason: 'request_expired' })))
    await expect(consentRequest('old')).rejects.toMatchObject({ failure: { kind: 'input', reason: 'request_expired', message: 'This request has expired. Start again from the app.' } })
  })

  it('reports a rejected scope as an input failure', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValueOnce(json(400, { reason: 'scope_rejected' })))
    await expect(decideConsent('handle', true, 'read_write')).rejects.toMatchObject({ failure: { kind: 'input', reason: 'scope_rejected' } })
  })

  it('treats a request view of an unknown shape as a contract mismatch', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json(200, { client: { name: 'x' } })))
    await expect(consentRequest('handle')).rejects.toMatchObject({ failure: { kind: 'contractMismatch' } })
  })
})
