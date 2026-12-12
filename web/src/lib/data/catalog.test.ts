import { QueryClient } from '@tanstack/react-query'
import { GolemClient } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { describe, expect, it } from 'vitest'
import type { IsoDateTime, Uuid } from '@/lib/contract/types'
import { pagedQuerySpecs, querySpecs } from './catalog'
import { pageSamples, querySamples as samples } from './samples'
import { documentCheckBatch } from './documentChecks'
import type { PagedQueryName, PlainQueryName } from './operations'
import { plannedPages, plannedQuery, runMutation } from './queries'

function client() {
  return new GolemClient({ queryClient: new QueryClient(), url: '/graphql', manifest: golemClientManifest, fetch: () => Promise.reject(new TypeError('offline')) })
}

const liveNames = Object.entries(querySpecs).filter(([, spec]) => spec.transport === 'live').map(([name]) => name as PlainQueryName)
const staticNames = Object.entries(querySpecs).filter(([, spec]) => spec.transport === 'static').map(([name]) => name as PlainQueryName)
const pagedNames = Object.keys(pagedQuerySpecs) as PagedQueryName[]

describe('query catalog against the generated client manifest', () => {
  it.each(liveNames)('%s is admitted as a live query', (name) => {
    for (const variables of samples[name]) {
      expect(() => plannedQuery(client(), name, variables)).not.toThrow()
      expect(plannedQuery(client(), name, variables).options.queryKey[1]).not.toBe('static')
    }
  })

  it.each(['upcomingBills', 'balanceTrend', 'monthlyHistory', 'holdings', 'transactionGroups', 'recurringView'] as const)(
    '%s stays live through a root that declares its invalidation dependencies',
    (name) => {
      expect(querySpecs[name].transport).toBe('live')
    },
  )

  it.each(pagedNames)('%s is a live list the client pages by its own continuation or cursor', (name) => {
    for (const variables of pageSamples[name]) {
      const { options } = plannedPages(client(), name, variables as never)
      expect(options.queryKey[0]).toBe('golem')
      expect(options.queryKey[1]).not.toBe('static')
      if (pagedQuerySpecs[name].transport === 'continuation') expect(options.queryKey.at(-1)).toBe('continuation')
    }
  })

  it.each(staticNames)('%s is a static query that golem refreshes by key', (name) => {
    for (const variables of samples[name]) {
      expect(plannedQuery(client(), name, variables).options.queryKey.slice(0, 2)).toEqual(['golem', 'static'])
    }
  })

  it.each(['cooldown', 'daily_limit_reached'] as const)('asks for sync availability again when a %s wait ends', (state) => {
    const availableAt = '2026-12-13T00:00:00Z' as IsoDateTime
    expect(querySpecs.syncAvailability.expiresAt?.({ state, availableAt, lastSyncedAt: null }, 0)).toBe(Date.parse(availableAt))
  })

  it('keeps the transaction feed live, paged by continuation, with the filters as typed arguments', () => {
    const { options } = plannedPages(client(), 'transactions', { filter: { direction: 'debit', text: 'lidl' }, take: 60 })
    expect(options.queryKey[0]).toBe('golem')
    expect(options.queryKey[1]).not.toBe('static')
    expect(options.queryKey.at(-1)).toBe('continuation')
    expect(options.queryKey.at(-2)).toMatchObject({ direction: 'DBIT', text: 'lidl', take: 60 })
  })

  it('leaves the own-account move policy to the server instead of sending a where', () => {
    const { options } = plannedPages(client(), 'transactions', { filter: {}, take: 60 })
    const variables = JSON.stringify(options.queryKey.at(-2))
    expect(variables).not.toContain('transferRole')
    expect(variables).not.toContain('where')
  })

  it('analyses every mutation document against the manifest before sending', async () => {
    const offline = client()
    await expect(runMutation(offline, 'deleteCategory', { id: 'c1' as Uuid })).rejects.toThrow()
  })
})

describe('document checks for the server limits', () => {
  it('prepares every catalog read and every later page of every list as a golem document check against this contract', () => {
    const batch = documentCheckBatch()
    expect(batch.contract).toBe(golemClientManifest.contract)
    const checked = new Set(batch.cases.map((entry) => entry.name.split(' ')[0]))
    expect([...checked].sort()).toEqual([...Object.keys(querySpecs), ...pagedNames].sort())
    for (const name of pagedNames) expect(batch.cases.some((entry) => entry.name.startsWith(`${name} `) && entry.name.includes('/page/'))).toBe(true)
  })
})
