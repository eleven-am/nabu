import { QueryClient } from '@tanstack/react-query'
import type { Credentials } from '@eleven-am/golem-client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { loadQuery } from '@/lib/data/queries'
import { createExecutor } from './executor'

function inParis() {
  const resolved = Intl.DateTimeFormat().resolvedOptions()
  vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockReturnValue({ ...resolved, timeZone: 'Europe/Paris' })
}

function clientInParis() {
  inParis()
  const sent: Headers[] = []
  const send = vi.fn().mockImplementation((_input: never, init?: RequestInit) => {
    sent.push(new Headers(init?.headers))
    return Promise.resolve(new Response(JSON.stringify({ data: { logoSettings: { configured: true } } }), { status: 200 }))
  })
  const sockets: Credentials[] = []
  const createSocket = (_url: string, _protocols: string | string[], credentials: Credentials) => {
    sockets.push(credentials)
    return { readyState: 0, send: () => undefined, close: () => undefined }
  }
  const client = createExecutor(new QueryClient(), 'http://nabu.test/graphql', { fetch: withIncarnation(send), createSocket })
  return { client, sent, sockets }
}

describe('the shared executor sends the viewer time zone', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('travels in a header on every query', async () => {
    const { client, sent } = clientInParis()

    await loadQuery(client, 'logoSettings', undefined, { staleTime: 0 })

    expect(sent.at(-1)?.get('X-Nabu-Timezone')).toBe('Europe/Paris')
  })

  it('travels in the connection parameters of the live socket', async () => {
    const { client, sockets } = clientInParis()

    const stop = client.transport.subscribe({ query: 'subscription { recurringViewChanges(show: all) }' }, { onAck: () => undefined, onEvent: () => undefined, onInterrupted: () => undefined, onEnd: () => undefined })
    await vi.waitFor(() => expect(sockets).toHaveLength(1))
    stop()
    client.transport.dispose()

    expect(sockets[0]?.connectionParams).toEqual({ timezone: 'Europe/Paris' })
  })
})
