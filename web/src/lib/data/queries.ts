import { CancelledError, type InfiniteData, type QueryFunctionContext } from '@tanstack/react-query'
import { readFragment, type ResultOf } from 'gql.tada'
import type { GolemClient } from '@eleven-am/golem-client'
import { golem } from '@/lib/golem/client'
import { DataError, failureOf } from '@/lib/golem/failures'
import { unauthorizedReports } from '@/lib/golem/unauthorized'
import { signOut } from '@/lib/golem/sessionHttp'
import { mutationSpecs, pagedQuerySpecs, querySpecs } from './catalog'
import type { Uuid } from '@/lib/contract/types'
import { EventFields, type EVENTS_TO_CHECK, type TRANSACTION_FEED } from './documents'
import type { MutationName, Mutations, PagedItem, PagedQueryName, PagedVariables, PlainQueryName, Queries, StandInScope } from './operations'
import { sendMutation, type PagedQuerySpec } from './plan'
import type { ListedEvent } from './mappers'

export interface QueryOptions {
  queryKey: readonly unknown[]
  queryFn: (context: QueryFunctionContext) => Promise<unknown>
}

export interface PlannedQuery<R> {
  options: QueryOptions
  select: (raw: unknown) => R
}

export function plannedQuery<N extends PlainQueryName>(client: GolemClient, name: N, variables: Queries[N]['variables']): PlannedQuery<Queries[N]['result']> {
  const spec = querySpecs[name]
  const planned = spec.plan(variables)
  const options = spec.transport === 'live' ? client.queryOptions(planned.document, planned.variables) : client.staticQueryOptions(planned.document, planned.variables)
  return { options, select: planned.map }
}

export interface LoadPolicy {
  staleTime?: number
  retry?: false
}

export function loadQuery<N extends PlainQueryName>(client: GolemClient, name: N, variables: Queries[N]['variables'], policy: LoadPolicy = {}): Promise<Queries[N]['result']> {
  const { options, select } = plannedQuery(client, name, variables)
  return client.queryClient.fetchQuery({ ...options, ...policy }).then(select)
}

const BOOTSTRAP_POLICY: LoadPolicy = { staleTime: 5_000, retry: false }

async function loadBootstrapOnce() {
  const reportsBefore = unauthorizedReports()
  try {
    return await loadQuery(golem, 'bootstrap', undefined, BOOTSTRAP_POLICY)
  } catch (error) {
    if (error instanceof CancelledError && unauthorizedReports() > reportsBefore) throw new DataError({ kind: 'unauthorized' })
    throw error
  }
}

async function clearStaleSession() {
  try {
    await signOut()
  } catch (error) {
    if (failureOf(error).kind !== 'unauthorized') throw error
  }
}

export async function loadBootstrap() {
  try {
    return await loadBootstrapOnce()
  } catch (error) {
    if (failureOf(error).kind !== 'unauthorized') throw error
    await clearStaleSession()
    return loadBootstrapOnce()
  }
}

export async function runMutation<N extends MutationName>(client: GolemClient, name: N, variables: Mutations[N]['variables']): Promise<Mutations[N]['result']> {
  await client.ready()
  const spec = mutationSpecs[name]
  return sendMutation(spec, (planned) => client.mutate(spec.document, planned), variables)
}

export function forgetBootstrap() {
  golem.queryClient.removeQueries({ queryKey: plannedQuery(golem, 'bootstrap', undefined).options.queryKey, exact: true })
}

export function plannedPages<N extends PagedQueryName>(client: GolemClient, name: N, variables: PagedVariables<N>) {
  const spec: PagedQuerySpec<PagedVariables<N>, PagedItem<N>, StandInScope<N>> = pagedQuerySpecs[name]
  const planned = spec.plan(variables)
  const options = spec.transport === 'continuation' ? client.continuationQueryOptions(planned.document, planned.variables) : client.infiniteQueryOptions(planned.document, planned.variables)
  return { options, mapPage: planned.map }
}

export function prefetchQuery<N extends PlainQueryName>(client: GolemClient, name: N, variables: Queries[N]['variables']) {
  return client.queryClient.prefetchQuery(plannedQuery(client, name, variables).options)
}

export function prefetchPages<N extends PagedQueryName>(client: GolemClient, name: N, variables: PagedVariables<N>) {
  const { options } = plannedPages(client, name, variables)
  return client.queryClient.prefetchInfiniteQuery({ ...options, pages: 1 } as Parameters<typeof client.queryClient.prefetchInfiniteQuery>[0])
}

type FeedPage = ResultOf<typeof TRANSACTION_FEED>
type CheckPage = ResultOf<typeof EVENTS_TO_CHECK>
type ListedPage = Partial<FeedPage> & Partial<CheckPage>

function listedEventsIn(data: unknown): ListedEvent[] {
  if (typeof data !== 'object' || data === null || !('pages' in data) || !Array.isArray(data.pages)) return []
  return data.pages.flatMap((page: ListedPage) => page.transactionFeed?.items ?? page.eventsToCheck?.items ?? [])
}

export function eventVariablesOf(eventId: Uuid | null, viewedFrom: Uuid | null): PagedVariables<'transactions'> {
  return { filter: { event: eventId ?? undefined }, take: 1, viewedFrom: viewedFrom ?? undefined }
}

export function listedEventPage(client: GolemClient, eventId: Uuid, viewedFrom: Uuid | null) {
  const planned = pagedQuerySpecs.transactions.plan(eventVariablesOf(eventId, viewedFrom))
  const options = client.continuationQueryOptions(planned.document, planned.variables)
  for (const [, data] of client.queryClient.getQueriesData({ queryKey: ['golem'] })) {
    const listed = listedEventsIn(data).find((event) => readFragment(EventFields, event).id === eventId)
    if (listed !== undefined) return { pages: [{ transactionFeed: { items: [listed] } }], pageParams: [options.initialPageParam] } satisfies InfiniteData<FeedPage, typeof options.initialPageParam>
  }
  return undefined
}
