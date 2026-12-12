import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { GolemClient } from '@eleven-am/golem-client'
import { golemClientManifest } from '@contract/zz_golem_client.gen'
import { beforeAll, describe, expect, it } from 'vitest'
import type { Category, LedgerEvent, RecurringSeries, Uuid } from '@/lib/contract/types'
import { failureOf, type DataFailure } from '@/lib/golem/failures'
import { mutationSpecs, pagedQuerySpecs, querySpecs } from './catalog'
import type { MutationName, Mutations, PagedItem, PagedQueryName, PagedVariables, PlainQueryName, Queries } from './operations'
import { plannedPages, runMutation } from './queries'
import { adminOnlyQueries, pageSamples, querySamples } from './samples'
import type { QueryPlan } from './plan'
import { loadQuery, plannedQuery } from './queries'

const base = requiredEnv('NABU_CONTRACT_URL')
const origin = requiredEnv('NABU_CONTRACT_ORIGIN')
const password = requiredEnv('NABU_CONTRACT_PASSWORD')

type NodeSocketConstructor = new (url: string, init: { protocols: string | string[]; headers: Record<string, string> }) => WebSocket
const NodeSocket = WebSocket as unknown as NodeSocketConstructor


function requiredEnv(name: string) {
  const value = process.env[name]
  if (!value) throw new Error(`${name} must be provided by the Go harness`)
  return value
}

async function signIn(username: string) {
  const response = await fetch(`${base}/v1/session`, { method: 'POST', headers: { 'content-type': 'application/json', origin }, body: JSON.stringify({ username, password }) })
  if (response.status !== 204) throw new Error(`sign in ${username}: HTTP ${response.status}`)
  const cookie = response.headers.getSetCookie().map((entry) => entry.split(';')[0]).join('; ')
  return new GolemClient({
    queryClient: new QueryClient(),
    url: `${base}/graphql`,
    manifest: golemClientManifest,
    fetch: (input, init) => fetch(input, { ...init, headers: { ...(init?.headers as Record<string, string>), cookie, origin } }),
    createSocket: (url, protocols) => new NodeSocket(url, { protocols, headers: { cookie, origin } }),
  })
}

type Outcome = 'ok' | DataFailure['kind']

async function outcomeOf(work: Promise<unknown>): Promise<Outcome> {
  try {
    await work
    return 'ok'
  } catch (error) {
    const failure = failureOf(error)
    if (failure.kind === 'input' || failure.kind === 'unknown') console.warn(`refused: ${failure.kind} ${failure.kind === 'input' ? failure.reason : ''} ${error instanceof Error ? error.message : ''}`)
    return failure.kind
  }
}

const exercised = new Set<string>()

async function readQuery<N extends PlainQueryName>(client: GolemClient, name: N, variables: Queries[N]['variables']): Promise<Queries[N]['result']> {
  exercised.add(name)
  const spec = querySpecs[name]
  if (spec.transport !== 'live') return loadQuery(client, name, variables, { staleTime: 0 })
  const planned = (spec.plan as (variables: unknown) => QueryPlan<Queries[N]['result']>)(variables)
  const raw = await client.transport.execute({ query: client.analyzer.analyze(planned.document).query, variables: planned.variables })
  return planned.map(raw)
}

const LIVE_DEADLINE_MS = 10_000

async function firstLivePayload<N extends PlainQueryName>(client: GolemClient, name: N, variables: Queries[N]['variables']) {
  const { options, select } = plannedQuery(client, name, variables)
  const stopLive = client.live.start()
  const observer = new QueryObserver(client.queryClient, { ...options, select })
  const query = client.queryClient.getQueryCache().build(client.queryClient, observer.options)
  const stopObserving = observer.subscribe(() => {})
  try {
    const deadline = Date.now() + LIVE_DEADLINE_MS
    for (;;) {
      const status = client.live.statusOf(query)
      const result = observer.getCurrentResult()
      if (result.isError) throw result.error
      if (status?.state === 'LIVE' && result.isSuccess) return result.data
      if (status && status.state !== 'CONNECTING' && status.state !== 'LIVE' && status.state !== 'RECOVERING') throw status.error ?? new Error(`live stream ${status.state}`)
      if (Date.now() > deadline) throw new Error(`live stream stayed ${status?.state ?? 'unopened'} for ${LIVE_DEADLINE_MS}ms`)
      await new Promise((resolve) => setTimeout(resolve, 50))
    }
  } finally {
    stopObserving()
    stopLive()
  }
}

async function readPages<N extends PagedQueryName>(client: GolemClient, name: N, variables: PagedVariables<N>, pages: number): Promise<PagedItem<N>[][]> {
  exercised.add(name)
  const { options, mapPage } = plannedPages(client, name, variables)
  const data = await client.queryClient.fetchInfiniteQuery({ ...options, pages } as Parameters<typeof client.queryClient.fetchInfiniteQuery>[0])
  return (data.pages as unknown[]).map(mapPage)
}

async function readFirstPage<N extends PagedQueryName>(client: GolemClient, name: N, variables: PagedVariables<N>): Promise<PagedItem<N>[]> {
  const [first = []] = await readPages(client, name, variables, 1)
  return first
}

function readFeed(client: GolemClient, variables: PagedVariables<'transactions'>, pages: number) {
  return readPages(client, 'transactions', variables, pages)
}

function write<N extends MutationName>(client: GolemClient, name: N, variables: Mutations[N]['variables']) {
  exercised.add(name)
  return runMutation(client, name, variables)
}

function label(name: string, variables: unknown) {
  return `${name} ${JSON.stringify(variables) ?? ''}`.trim().slice(0, 160)
}

describe('every query document runs against the real server as the admin', () => {
  let admin: GolemClient
  beforeAll(async () => {
    admin = await signIn(requiredEnv('NABU_CONTRACT_ADMIN'))
  })

  for (const name of Object.keys(querySamples) as PlainQueryName[]) {
    for (const variables of querySamples[name]) {
      it(label(name, variables), async () => {
        await readQuery(admin, name, variables as never)
      })
    }
  }

  for (const name of Object.keys(pageSamples) as PagedQueryName[]) {
    for (const variables of pageSamples[name]) {
      it(label(name, variables), async () => {
        const pages = await readPages(admin, name, variables as never, 2)
        expect(pages.length).toBeGreaterThan(0)
      })
    }
  }

  it('pages the unfiltered feed past its first page without repeating rows', async () => {
    const pages = await readFeed(admin, { filter: {}, take: 5 }, 2)
    expect(pages).toHaveLength(2)
    const ids = pages.flat().map((row) => row.id)
    expect(new Set(ids).size).toBe(ids.length)
  })

  describe('live subscriptions', () => {
    const liveQueries = (Object.keys(querySpecs) as PlainQueryName[]).filter((name) => querySpecs[name].transport === 'live')
    for (const name of liveQueries) {
      it(`${name} opens its stream and delivers the first payload`, async () => {
        const [variables] = querySamples[name]
        const payload = await firstLivePayload(admin, name, variables as never)
        expect(payload).toBeDefined()
      })
    }
  })

  it('has seeded data to show for the analytics the overview and monthly pages read', async () => {
    const holdings = await readQuery(admin, 'holdings', undefined)
    expect(holdings.map((holding) => holding.currency).sort()).toEqual(['EUR', 'GBP'])
    expect((await readQuery(admin, 'monthlyHistory', { months: 12 })).length).toBeGreaterThan(0)
    const series = (await readFirstPage(admin, 'recurringEntries', { show: 'all', search: '' })).map((entry) => entry.series)
    expect(series.length).toBeGreaterThan(0)
    expect(series.every((entry) => entry.name.trim() !== '')).toBe(true)
    const payments = await readFirstPage(admin, 'recurringPayments', { seriesId: (series[0] as RecurringSeries).id })
    expect(payments.length).toBeGreaterThan(0)
    expect(payments.every((payment, index) => index === 0 || (payments[index - 1] as typeof payment).date >= payment.date)).toBe(true)
  })

  describe('mutations', () => {
    let category: Category
    let purchase: LedgerEvent
    let other: LedgerEvent
    let series: RecurringSeries

    beforeAll(async () => {
      const purchases = (await readFeed(admin, { filter: { direction: 'debit' }, take: 20 }, 1))[0]?.filter((row) => row.kind === 'purchase' && row.payeeKey !== '') ?? []
      purchase = purchases[0] as LedgerEvent
      other = purchases.find((row) => row.payeeKey !== purchase.payeeKey) as LedgerEvent
      expect(purchase).toBeDefined()
      expect(other).toBeDefined()
    })

    it('creates a category and recolours it', async () => {
      category = await write(admin, 'createCategory', { name: 'Sweep pets', color: 'sand' })
      category = await write(admin, 'updateCategory', { id: category.id, color: 'olive' })
      expect(category.color).toBe('olive')
    })

    it('renames a category', async () => {
      const renamed = await write(admin, 'updateCategory', { id: category.id, name: 'Sweep animals' })
      expect(renamed.name).toBe('Sweep animals')
    })

    it('creates a tab, renames it, adds and removes a transaction, then deletes it', async () => {
      const tab = await write(admin, 'createTab', { name: 'Sweep trip', note: null })
      const renamed = await write(admin, 'updateTab', { id: tab.id, name: 'Sweep holiday', note: 'two days' })
      expect(renamed.name).toBe('Sweep holiday')
      expect(await write(admin, 'addToTab', { tabId: tab.id, eventIds: [purchase.id] })).toBe(true)
      expect(await write(admin, 'removeFromTab', { tabId: tab.id, eventIds: [purchase.id] })).toBe(true)
      expect(await write(admin, 'deleteTab', { id: tab.id })).toBe(true)
    })

    it('assigns the category to a payee and to one event, then resets both', async () => {
      const { payeeKey } = purchase
      expect(await write(admin, 'assignCategory', { scope: { payeeKey }, categoryId: category.id })).toBe(true)
      expect(await write(admin, 'assignCategory', { scope: { eventId: purchase.id }, categoryId: category.id })).toBe(true)
      expect(await write(admin, 'assignCategory', { scope: { eventId: purchase.id }, categoryId: null })).toBe(true)
      expect(await write(admin, 'resetCategory', { scope: { eventId: purchase.id } })).toBe(true)
      expect(await write(admin, 'resetCategory', { scope: { payeeKey } })).toBe(true)
    })

    it('lists the events that need a look', async () => {
      expect(Array.isArray(await readFirstPage(admin, 'eventsToCheck', undefined))).toBe(true)
    })

    it('merges and splits two lines, and marks a line a move and not a move', async () => {
      expect(await write(admin, 'mergeRecords', { recordId: purchase.faceRecordID, otherRecordId: other.faceRecordID })).toBe(true)
      expect(await write(admin, 'splitRecord', { recordId: other.faceRecordID })).toBe(true)
      expect(await write(admin, 'splitRecord', { recordId: purchase.faceRecordID })).toBe(true)
      expect(await write(admin, 'markMove', { recordId: purchase.faceRecordID, accountId: null, alwaysForPayee: false })).toBe(true)
      expect(await write(admin, 'markNotMove', { recordId: purchase.faceRecordID })).toBe(true)
    })

    it('marks a line a refund and then income', async () => {
      expect(await write(admin, 'markRefund', { recordId: other.faceRecordID })).toBe(true)
      expect(await write(admin, 'markIncome', { recordId: other.faceRecordID })).toBe(true)
    })

    it('says two payees are the same and then that they are not', async () => {
      expect(await write(admin, 'samePayee', { payeeKey: other.payeeKey, sameAs: purchase.payeeKey })).toBe(true)
      expect(await write(admin, 'notSamePayee', { payeeKey: other.payeeKey })).toBe(true)
    })

    it('lists the payees that need a category and files several payees at once', async () => {
      const payees = await readFirstPage(admin, 'uncategorisedPayees', undefined)
      expect(payees.every((payee) => payee.name.trim() !== '' && payee.paymentCount > 0)).toBe(true)
      const { payeeKey } = purchase
      expect(Array.isArray(await readFirstPage(admin, 'similarPayees', { payeeKey, categoryId: category.id }))).toBe(true)
      expect(await write(admin, 'assignCategoryToPayees', { payeeKeys: [payeeKey], categoryId: category.id })).toBe(true)
      expect(await write(admin, 'assignCategoryToSimilarPayees', { payeeKey, categoryId: category.id })).toBeGreaterThanOrEqual(0)
      expect(await write(admin, 'resetCategory', { scope: { payeeKey } })).toBe(true)
    })

    it('marks, dismisses and restores a recurring series', async () => {
      const booked = (await readFeed(admin, { filter: { direction: 'debit' }, take: 20 }, 1))[0]?.find((row) => row.kind === 'purchase' && row.payeeKey !== '' && !row.pending)
      expect(booked).toBeDefined()
      series = await write(admin, 'markRecurring', { eventId: (booked as LedgerEvent).id, frequency: 'monthly', pricing: null })
      expect((await readQuery(admin, 'recurringSeriesOfEvent', { eventId: (booked as LedgerEvent).id }))?.id).toBe(series.id)
      expect((await write(admin, 'dismissRecurring', { seriesId: series.id })).status).toBe('dismissed')
      expect((await write(admin, 'restoreRecurring', { seriesId: series.id })).status).toBe('active')
    })

    it('marks alerts read, reports an unknown alert as not found and switches price emails off and on', async () => {
      expect(await write(admin, 'markAlertsRead', undefined)).toBe(true)
      expect(await outcomeOf(write(admin, 'dismissAlert', { alertId: '00000000-0000-4000-8000-000000000000' as Uuid }))).toBe('notFound')
      expect(await write(admin, 'updateNotificationPreferences', { priceAlertEmails: false })).toEqual({ priceAlertEmails: false })
      expect(await readQuery(admin, 'notificationPreferences', undefined)).toEqual({ priceAlertEmails: false })
      expect(await write(admin, 'updateNotificationPreferences', { priceAlertEmails: true })).toEqual({ priceAlertEmails: true })
    })

    it('sets and clears a merchant website', async () => {
      const merchantKey = purchase.payeeKey
      expect(await write(admin, 'setMerchantWebsite', { merchantKey, domain: 'example.com' })).toBe(true)
      expect(await write(admin, 'setMerchantWebsite', { merchantKey, domain: null })).toBe(true)
    })

    it('deletes the category', async () => {
      expect(await write(admin, 'deleteCategory', { id: category.id })).toBe(true)
    })

    it('creates and revokes an API key', async () => {
      const created = await write(admin, 'createApiKey', { name: 'sweep', scope: 'read', expiresInDays: 7 })
      expect(created.key).toBeTruthy()
      expect((await write(admin, 'revokeApiKey', { id: created.apiKey.id as Uuid })).revokedAt).toBeTruthy()
    })

    it('creates and revokes an invite', async () => {
      const created = await write(admin, 'createInvite', { email: 'sweep@nabu.test', expiresInDays: 7 })
      expect(created.code).toBeTruthy()
      expect((await write(admin, 'revokeInvite', { id: created.invite.id as Uuid })).revokedAt).toBeTruthy()
    })

    it('changes the admin email', async () => {
      expect((await write(admin, 'setMyEmail', { email: 'admin-sweep@nabu.test' })).email).toBe('admin-sweep@nabu.test')
    })

    it('saves mail settings, then reads them back', async () => {
      const saved = await write(admin, 'updateMailSettings', { host: 'smtp.sweep.test', port: 587, username: 'sweep', password: 'secret', fromAddress: 'nabu@sweep.test', security: 'starttls' })
      expect(saved.passwordSet).toBe(true)
      expect((await readQuery(admin, 'mailSettings', undefined))?.host).toBe('smtp.sweep.test')
    })

    it('reaches the mail server when sending the test email, which the sandbox cannot', async () => {
      expect(['ok', 'input', 'unknown']).toContain(await outcomeOf(write(admin, 'sendTestEmail', undefined)))
    })

    it('turns merchant logos on and off', async () => {
      expect((await write(admin, 'updateLogoSettings', { apiKey: 'sweep-key' })).configured).toBe(true)
      expect((await write(admin, 'updateLogoSettings', { apiKey: null })).configured).toBe(false)
    })

    it('keeps payee names off without contacting DescriptorAPI and refuses a blank key', async () => {
      expect(await write(admin, 'updateDescriptorSettings', { apiKey: null })).toEqual({ configured: false, health: null, remainingLookups: null })
      expect(await readQuery(admin, 'descriptorSettings', undefined)).toEqual({ configured: false, health: null, remainingLookups: null })
      expect(await outcomeOf(write(admin, 'updateDescriptorSettings', { apiKey: '  ' }))).toBe('input')
    })

    it('refuses banking credentials that are not a key, as an input error', async () => {
      expect(await outcomeOf(write(admin, 'setBankingCredentials', { appID: 'sweep', privateKeyPem: 'not a key' }))).toBe('input')
    })

    it('starts a bank connection', async () => {
      const started = await write(admin, 'startBankConnection', { aspspName: 'Nordea', aspspCountry: 'FI' })
      expect(started.authorizationUrl).toMatch(/^https?:/)
    })

    it('answers a sync request with a run or a cooldown refusal', async () => {
      expect(['ok', 'input']).toContain(await outcomeOf(write(admin, 'requestSync', {})))
    })

    it('reports a grant that does not exist as not found', async () => {
      expect(await outcomeOf(write(admin, 'revokeOAuthGrant', { id: '00000000-0000-4000-8000-000000000009' as Uuid }))).toBe('notFound')
    })

    it('refuses a wrong current password as an input error', async () => {
      expect(await outcomeOf(write(admin, 'changePassword', { currentPassword: 'wrong wrong wrong', newPassword: 'another long password' }))).toBe('input')
    })
  })

  it('left no operation of the catalog unexercised', () => {
    const expected = [...Object.keys(querySpecs), ...Object.keys(pagedQuerySpecs), ...Object.keys(mutationSpecs)]
    expect(expected.filter((name) => !exercised.has(name))).toEqual([])
  })
})

describe('the member sees only what a member may read and write', () => {
  let member: GolemClient
  beforeAll(async () => {
    member = await signIn(requiredEnv('NABU_CONTRACT_MEMBER'))
  })

  for (const name of Object.keys(querySamples) as PlainQueryName[]) {
    for (const variables of querySamples[name]) {
      const adminOnly = adminOnlyQueries.includes(name)
      it(`${adminOnly ? 'refuses' : 'serves'} ${label(name, variables)}`, async () => {
        const outcome = await outcomeOf(readQuery(member, name, variables as never))
        expect(outcome).toBe(adminOnly ? 'forbidden' : 'ok')
      })
    }
  }

  for (const name of Object.keys(pageSamples) as PagedQueryName[]) {
    for (const variables of pageSamples[name]) {
      const adminOnly = adminOnlyQueries.includes(name)
      it(`${adminOnly ? 'refuses' : 'serves'} the pages of ${label(name, variables)}`, async () => {
        expect(await outcomeOf(readPages(member, name, variables as never, 2))).toBe(adminOnly ? 'forbidden' : 'ok')
      })
    }
  }

  it('manages its own categories and API keys', async () => {
    const category = await write(member, 'createCategory', { name: 'Member pets', color: 'ink' })
    expect(await write(member, 'deleteCategory', { id: category.id })).toBe(true)
    const key = await write(member, 'createApiKey', { name: 'member', scope: 'read', expiresInDays: 7 })
    expect((await write(member, 'revokeApiKey', { id: key.apiKey.id as Uuid })).revokedAt).toBeTruthy()
  })

  it('refuses every admin-only mutation as forbidden', async () => {
    const refusals = await Promise.all([
      outcomeOf(write(member, 'createInvite', { email: 'x@nabu.test', expiresInDays: 7 })),
      outcomeOf(write(member, 'updateMailSettings', { host: 'h', port: 25, username: 'u', password: 'p', fromAddress: 'a@b.test', security: 'none' })),
      outcomeOf(write(member, 'updateLogoSettings', { apiKey: null })),
      outcomeOf(write(member, 'updateDescriptorSettings', { apiKey: null })),
      outcomeOf(write(member, 'setBankingCredentials', { appID: 'x', privateKeyPem: 'y' })),
    ])
    expect(refusals).toEqual(['forbidden', 'forbidden', 'forbidden', 'forbidden', 'forbidden'])
  })
})

