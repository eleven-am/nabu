import { QueryClient } from '@tanstack/react-query'
import { GolemClient } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { describe, expect, it, vi } from 'vitest'
import { withIncarnation } from '@/testing/incarnation'
import type { Uuid } from '@/lib/contract/types'
import { runMutation } from './queries'

function clientAnswering(data: unknown) {
  const send = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data }), { status: 200, headers: { 'content-type': 'application/json' } }))
  const client = new GolemClient({ queryClient: new QueryClient(), url: '/graphql', manifest: golemClientManifest, fetch: withIncarnation(send) })
  return { client, sentVariables: () => JSON.parse(send.mock.calls.at(-1)?.[1].body).variables }
}

const apiKey = { id: 'k1', name: 'ci', prefix: 'nb_1', scope: 'read', createdAt: null, expiresAt: null, revokedAt: null }

describe('mutation catalog', () => {
  it('renames the country argument the bank connection mutation expects', async () => {
    const { client, sentVariables } = clientAnswering({ startBankConnection: { authorizationUrl: 'https://bank.example/auth' } })
    const result = await runMutation(client, 'startBankConnection', { aspspName: 'Nordea', aspspCountry: 'FI' })
    expect(sentVariables()).toEqual({ aspspName: 'Nordea', country: 'FI' })
    expect(result).toEqual({ authorizationUrl: 'https://bank.example/auth' })
  })

  it('sends the banking app id under the schema argument name', async () => {
    const { client, sentVariables } = clientAnswering({ setBankingCredentials: { id: 'b1', appID: 'app-1', createdAt: null, updatedAt: null } })
    await runMutation(client, 'setBankingCredentials', { appID: 'app-1', privateKeyPem: 'pem' })
    expect(sentVariables()).toEqual({ appId: 'app-1', privateKeyPem: 'pem' })
  })

  it('returns a created key together with its one-time secret', async () => {
    const { client } = clientAnswering({ createApiKey: { key: 'nb_secret', apiKey } })
    const created = await runMutation(client, 'createApiKey', { name: 'ci', scope: 'read', expiresInDays: 30 })
    expect(created.key).toBe('nb_secret')
    expect(created.apiKey.name).toBe('ci')
  })

  it.each([true, false])('reports whether the server emailed the invite (%s)', async (emailed) => {
    const { client } = clientAnswering({
      createInvite: { code: 'K7Q2MX', emailed, invite: { id: 'i1', email: 'a@example.test', createdAt: null, expiresAt: null, usedAt: null, revokedAt: null } },
    })
    const created = await runMutation(client, 'createInvite', { email: 'a@example.test', expiresInDays: 7 })
    expect(created).toMatchObject({ code: 'K7Q2MX', emailed, invite: { email: 'a@example.test' } })
  })

  it('files several payees under one category in a single request', async () => {
    const { client, sentVariables } = clientAnswering({ assignCategoryToPayees: true })
    expect(await runMutation(client, 'assignCategoryToPayees', { payeeKeys: ['ps5521', 'ps7788'], categoryId: 'c1' as Uuid })).toBe(true)
    expect(sentVariables()).toEqual({ payeeKeys: ['ps5521', 'ps7788'], categoryId: 'c1' })
  })

  it('assigns a category to one event scope', async () => {
    const { client, sentVariables } = clientAnswering({ assignCategory: true })
    expect(await runMutation(client, 'assignCategory', { scope: { eventId: 'e1' as Uuid }, categoryId: 'c1' as Uuid })).toBe(true)
    expect(sentVariables()).toEqual({ scope: { eventId: 'e1' }, categoryId: 'c1' })
  })

  it('sends a correction about one bank line', async () => {
    const { client, sentVariables } = clientAnswering({ markMove: true })
    expect(await runMutation(client, 'markMove', { recordId: 'r1' as Uuid, accountId: null, alwaysForPayee: true })).toBe(true)
    expect(sentVariables()).toEqual({ recordId: 'r1', accountId: null, alwaysForPayee: true })
  })
})
