import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Uuid } from '@/lib/contract/types'
import { announcer, type Announcement } from '@/lib/announce/announcer'
import { DataError } from '@/lib/golem/failures'
import { useSettingsSectionsViewModel } from './useSettingsSectionsViewModel'

const refusal = new DataError({ kind: 'input', reason: 'busy', message: 'The server refused that' })

const queried = vi.hoisted(() => ({ data: {} as Record<string, unknown>, errors: {} as Record<string, Error>, mutated: [] as unknown[], refuse: true }))

function readOf(name: string) {
  const error = queried.errors[name]
  if (error) return { isPending: false, isError: true, error, data: undefined }
  if (!(name in queried.data)) return { isPending: true, isError: false, error: null, data: undefined }
  return { isPending: false, isError: false, error: null, data: queried.data[name] }
}

vi.mock('@/lib/data/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/data/hooks')>()),
  useNabuQuery: (name: string) => readOf(name),
  useNabuPages: (name: string) => ({ items: readOf(name), hasMore: false, loadingMore: false, loadMore: () => undefined }),
  useNabuMutation: () => ({
    isPending: false,

    mutateAsync: (variables: unknown) => {
      queried.mutated.push(variables)
      return queried.refuse ? Promise.reject(refusal) : Promise.resolve({})
    },
  }),
}))

let spoken: Announcement[] = []
let stop: () => void

beforeEach(() => {
  queried.data = {}
  queried.errors = {}
  queried.mutated = []
  queried.refuse = true
  spoken = []
  stop = announcer.on('announced', (announcement) => spoken.push(announcement))
})

afterEach(() => stop())

describe('settings failure announcements', () => {
  it('announces a failed revoke', async () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    await act(async () => {
      await result.current.revokeKey('k1' as Uuid)
    })
    expect(spoken.map((entry) => entry.text)).toEqual(['The server refused that'])
  })

  it('announces a successful revoke as good news', async () => {
    queried.refuse = false
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    await act(async () => {
      await result.current.revokeKey('k1' as Uuid)
    })
    expect(spoken).toEqual([expect.objectContaining({ text: 'API key revoked', tone: 'good' })])
  })

  it('announces a failed category removal instead of rejecting', async () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    await act(() => result.current.removeCategory('c1' as Uuid, 'Pets'))
    expect(spoken.map((entry) => entry.text)).toEqual(['The server refused that'])
  })
})

describe('payee names section', () => {
  it('is off until a DescriptorAPI key is saved', () => {
    queried.data.descriptorSettings = { configured: false, health: null, remainingLookups: null }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.payeeNames).toEqual({ state: 'ready', on: false })
  })

  it('reports the lookups left this month when the key works', () => {
    queried.data.descriptorSettings = { configured: true, health: 'ok', remainingLookups: 412 }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.payeeNames).toEqual({ state: 'ready', on: true, healthy: true, summary: 'On · card and direct debit payees are named by DescriptorAPI · 412 lookups left this month' })
  })

  it('says the remaining lookups are unavailable instead of reporting none', () => {
    queried.data.descriptorSettings = { configured: true, health: 'ok', remainingLookups: null }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.payeeNames).toMatchObject({ healthy: true, summary: expect.stringContaining('remaining lookups unavailable') })
  })

  it('shows a key DescriptorAPI rejected as rejected, not on', () => {
    queried.data.descriptorSettings = { configured: true, health: 'key_rejected', remainingLookups: null }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.payeeNames).toEqual({ state: 'ready', on: true, healthy: false, summary: 'DescriptorAPI rejected the key. Payees keep the names the bank sends until it is replaced.' })
  })

  it('shows an unreachable DescriptorAPI as unchecked, not on', () => {
    queried.data.descriptorSettings = { configured: true, health: 'unreachable', remainingLookups: null }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.payeeNames).toMatchObject({ healthy: false, summary: 'DescriptorAPI could not be reached to check the key.' })
  })

  it('announces a failed turn off', async () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    await act(() => result.current.turnOffPayeeNames())
    expect(spoken.map((entry) => entry.text)).toEqual(['The server refused that'])
  })
})

describe('failed settings reads', () => {
  const unreachable = new DataError({ kind: 'network' })

  it.each(['categories', 'grants', 'keys', 'invites', 'email', 'mail', 'banking', 'logos', 'payeeNames'] as const)('reports a failed %s read instead of an empty or off section', (section) => {
    const query = { categories: 'categories', grants: 'oauthGrants', keys: 'apiKeys', invites: 'invites', email: 'viewer', mail: 'mailSettings', banking: 'bankingCredentials', logos: 'logoSettings', payeeNames: 'descriptorSettings' }[section]
    queried.errors[query] = unreachable
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current[section]).toEqual({ state: 'error', failure: { kind: 'network' } })
  })

  it('keeps a section loading until its read answers', () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.logos).toEqual({ state: 'loading' })
    expect(result.current.keys).toEqual({ state: 'loading' })
  })
})

describe('price alert emails', () => {
  it('is loading until the preference has loaded', () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.notifications).toEqual({ state: 'loading' })
  })

  it('reports the saved preference', () => {
    queried.data.notificationPreferences = { priceAlertEmails: false }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.notifications).toEqual({ state: 'ready', priceAlertEmails: false })
  })

  it('reports why the preference could not be loaded', () => {
    queried.errors.notificationPreferences = refusal
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    expect(result.current.notifications).toMatchObject({ state: 'error', failure: { kind: 'input', message: 'The server refused that' } })
  })

  it('saves the switch and announces a refusal', async () => {
    queried.data.notificationPreferences = { priceAlertEmails: true }
    const { result } = renderHook(() => useSettingsSectionsViewModel())
    await act(async () => {
      await result.current.setPriceAlertEmails(false)
    })
    expect(queried.mutated).toEqual([{ priceAlertEmails: false }])
    expect(spoken.map((entry) => entry.text)).toEqual(['The server refused that'])
  })
})

describe('settings sections by sign-in mode', () => {
  const setupOf = (authMode: string) => ({ setup: { authMode }, viewer: null })

  it.each([
    ['builtin', true],
    ['oidc', false],
    ['proxy', false],
  ])('in %s mode manages credentials: %s', (authMode, expected) => {
    queried.data = { bootstrap: setupOf(authMode) }

    const { result } = renderHook(() => useSettingsSectionsViewModel())

    expect(result.current.managesCredentials).toBe(expected)
  })

  it('does not show credential sections while the mode is still unknown', () => {
    const { result } = renderHook(() => useSettingsSectionsViewModel())

    expect(result.current.managesCredentials).toBe(false)
  })
})
