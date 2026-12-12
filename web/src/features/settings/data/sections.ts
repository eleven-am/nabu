import type { ApiKey, DescriptorSettingsView, Invite, OAuthGrant, Uuid } from '@/lib/contract/types'
import { formatRelative } from '@/lib/dates/format'

export interface GrantRow {
  id: Uuid
  name: string
  detail: string
}

export interface KeyRow {
  id: Uuid
  name: string
  detail: string
}

export interface InviteRow {
  id: Uuid
  email: string
  detail: string
}

export type PayeeNamesView = { on: false } | { on: true; healthy: boolean; summary: string }

export function listOf<Row>(rows: Row[]): { rows: Row[] } | null {
  return rows.length === 0 ? null : { rows }
}

function grantDetailOf(grant: OAuthGrant, now: number) {
  const access = grant.scope === 'read_write' ? 'Can read and act' : 'Can read'
  return grant.lastUsedAt ? `${access} · used ${formatRelative(grant.lastUsedAt, now)}` : access
}

function keyDetailOf(key: ApiKey, now: number) {
  const access = `${key.prefix ?? ''}… · ${key.scope === 'read_write' ? 'read and write' : 'read'}`
  return key.expiresAt ? `${access} · expires ${formatRelative(key.expiresAt, now)}` : access
}

export function grantRowsOf(grants: OAuthGrant[], now: number): GrantRow[] {
  return grants.flatMap((grant) => (grant.id ? [{ id: grant.id, name: grant.clientName ?? 'Unnamed app', detail: grantDetailOf(grant, now) }] : []))
}

export function keyRowsOf(keys: ApiKey[], now: number): KeyRow[] {
  return keys.flatMap((key) => (key.id ? [{ id: key.id, name: key.name ?? 'Unnamed key', detail: keyDetailOf(key, now) }] : []))
}

export function inviteRowsOf(invites: Invite[], now: number): InviteRow[] {
  return invites.flatMap((invite) => (invite.id && invite.expiresAt ? [{ id: invite.id, email: invite.email ?? 'no address', detail: `expires ${formatRelative(invite.expiresAt, now)}` }] : []))
}

function lookupsLeft(remaining: number | null) {
  if (remaining === null) return 'remaining lookups unavailable'
  return `${remaining} ${remaining === 1 ? 'lookup' : 'lookups'} left this month`
}

const unhealthy = {
  key_rejected: 'DescriptorAPI rejected the key. Payees keep the names the bank sends until it is replaced.',
  key_unreadable: 'The saved key can no longer be read. Replace it to keep naming payees.',
  unreachable: 'DescriptorAPI could not be reached to check the key.',
} as const

export function payeeNamesOf(settings: DescriptorSettingsView): PayeeNamesView {
  if (!settings.configured) return { on: false }
  if (settings.health !== 'ok') return { on: true, healthy: false, summary: unhealthy[settings.health ?? 'unreachable'] }
  return { on: true, healthy: true, summary: `On · card and direct debit payees are named by DescriptorAPI · ${lookupsLeft(settings.remainingLookups)}` }
}
