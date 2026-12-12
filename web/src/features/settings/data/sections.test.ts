import { print } from 'graphql'
import { describe, expect, it } from 'vitest'
import type { ApiKey, Invite, IsoDateTime, OAuthGrant, Uuid } from '@/lib/contract/types'
import { pagedQuerySpecs } from '@/lib/data/catalog'
import { grantRowsOf, inviteRowsOf, keyRowsOf } from './sections'

const past = '2020-01-01T00:00:00Z' as IsoDateTime

describe('settings rows', () => {
  it.each([
    ['invites', 'openInvites'],
    ['apiKeys', 'activeApiKeys'],
    ['oauthGrants', 'activeOAuthGrants'],
  ] as const)('%s come from the server list %s, which leaves out revoked, used and expired rows', (name, root) => {
    expect(print(pagedQuerySpecs[name].plan(undefined).document)).toContain(root)
  })

  it('lists every row the server sends without filtering it again', () => {
    const key: ApiKey = { id: 'k1' as Uuid, name: 'agent', prefix: 'nbu_1', scope: 'read', createdAt: past, expiresAt: past, lastUsedAt: null, revokedAt: past }
    const grant: OAuthGrant = { id: 'g1' as Uuid, clientName: 'Claude', clientKind: null, scope: 'read', createdAt: past, lastUsedAt: null, revokedAt: past }
    const invite: Invite = { id: 'i1' as Uuid, email: 'a@example.test', createdAt: past, expiresAt: past, usedAt: past, revokedAt: past }

    expect(keyRowsOf([key], 0).map((row) => row.id)).toEqual(['k1'])
    expect(grantRowsOf([grant], 0).map((row) => row.id)).toEqual(['g1'])
    expect(inviteRowsOf([invite], 0).map((row) => row.id)).toEqual(['i1'])
  })
})
