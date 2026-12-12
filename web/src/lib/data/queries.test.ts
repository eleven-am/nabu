import { QueryClient } from '@tanstack/react-query'
import { GolemClient } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import { failureOf } from '@/lib/golem/failures'
import { loadQuery } from './queries'

const logoSettings = { logoSettings: { configured: true } }

function setup() {
  const send = vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ data: logoSettings }), { status: 200 })))
  const queryClient = new QueryClient()
  const client = new GolemClient({ queryClient, url: '/graphql', manifest: golemClientManifest, fetch: withIncarnation(send) })
  return { client, queryClient, send }
}

describe('a request rejected by the server for its credential', () => {
  it('classifies an HTTP 401 with a plain-text body as an unauthorized failure', async () => {
    const queryClient = new QueryClient()
    const client = new GolemClient({ queryClient, url: '/graphql', manifest: golemClientManifest, fetch: withIncarnation(() => Promise.resolve(new Response('unauthorized', { status: 401 }))) })
    const error = await loadQuery(client, 'logoSettings', undefined, { staleTime: 0 }).catch((reason: unknown) => reason)
    expect(failureOf(error)).toEqual({ kind: 'unauthorized' })
  })
})

describe('loading a static query through the golem options', () => {
  it('maps the response and caches it under a golem static key', async () => {
    const { client, queryClient } = setup()
    const result = await loadQuery(client, 'logoSettings', undefined)
    expect(result).toEqual(logoSettings.logoSettings)
    const [entry] = queryClient.getQueryCache().getAll()
    expect(entry?.queryKey.slice(0, 2)).toEqual(['golem', 'static'])
  })

  it('serves a second load from the cache and refetches when asked for fresh data', async () => {
    const { client, send } = setup()
    await loadQuery(client, 'logoSettings', undefined, { staleTime: 60_000 })
    await loadQuery(client, 'logoSettings', undefined, { staleTime: 60_000 })
    expect(send).toHaveBeenCalledTimes(1)
    await loadQuery(client, 'logoSettings', undefined, { staleTime: 0 })
    expect(send).toHaveBeenCalledTimes(2)
  })
})
