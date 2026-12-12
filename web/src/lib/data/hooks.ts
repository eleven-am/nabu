import { useCallback, useEffect, useRef, useState } from 'react'
import { useGolemClient, useGolemContinuationQuery, useGolemInfiniteQuery, useGolemMutation, useGolemQuery, useGolemStaticQuery } from '@eleven-am/golem-react'
import type { Uuid } from '@/lib/contract/types'
import { useSessionState } from '@/lib/session/session'
import type { ViewState } from '@/ui/StateView'
import { mutationSpecs, pagedQuerySpecs, querySpecs } from './catalog'
import { refreshDelayOf } from './freshness'
import { sendMutation, type GolemQuerySpec, type MutationSpec, type PagedQuerySpec } from './plan'
import { eventVariablesOf, listedEventPage } from './queries'
import { failureOf, type MutationName, type Mutations, type PagedItem, type PagedQueryName, type PagedVariables, type PlainQueryName, type Queries, type StandInScope } from './operations'

function unchangedIn<V>(names: readonly (keyof V)[], previous: V, next: V) {
  return names.every((name) => previous[name] === next[name])
}

interface StandIn {
  placeholderData: (<T>(previousData: T | undefined) => T | undefined) | undefined
  settle: () => void
}

function useStandIn<S>(scope: S, unchanged: readonly (keyof S)[] | undefined): StandIn {
  const shown = useRef<{ scope: S } | null>(null)
  const placeholderData = useCallback(
    <T,>(previousData: T | undefined) => {
      const previous = shown.current
      return previous !== null && unchanged !== undefined && unchangedIn(unchanged, previous.scope, scope) ? previousData : undefined
    },
    [unchanged, scope],
  )
  const settle = useCallback(() => {
    shown.current = { scope }
  }, [scope])
  return { placeholderData: unchanged === undefined ? undefined : placeholderData, settle }
}

function useStandInSettling({ settle }: StandIn, result: { isSuccess: boolean; isPlaceholderData: boolean }) {
  const settled = result.isSuccess && !result.isPlaceholderData
  useEffect(() => {
    if (settled) settle()
  }, [settle, settled])
}

function useSignedIn() {
  return useSessionState((state) => state.status === 'signedIn')
}

export function useNabuQuery<N extends PlainQueryName>(
  name: N,
  variables: Queries[N]['variables'],
  enabled = true,
  changedAt?: number,
) {
  const signedIn = useSignedIn()
  const spec: GolemQuerySpec<Queries[N]['variables'], Queries[N]['result']> = querySpecs[name]
  const planned = spec.plan(variables)
  const standIn = useStandIn(variables, spec.standsInWhileUnchanged)
  const useRead = spec.transport === 'live' ? useGolemQuery : useGolemStaticQuery
  const result = useRead(planned.document, planned.variables, {
    select: planned.map,
    enabled: enabled && (signedIn || spec.audience === 'anyone'),
    placeholderData: standIn.placeholderData,
    refetchInterval: ({ state }) => {
      if (state.data === undefined) return false
      const expiresAt = spec.expiresAt?.(planned.map(state.data), state.dataUpdatedAt) ?? null
      return refreshDelayOf({ fetchedAt: state.dataUpdatedAt, expiresAt }, changedAt, Date.now())
    },
  })
  useStandInSettling(standIn, result)
  return result
}

export interface NabuPagesOptions<N extends PagedQueryName> {
  standsInWhileUnchanged?: readonly (keyof StandInScope<N>)[]
  enabled?: boolean
}

export function useNabuPages<N extends PagedQueryName>(name: N, variables: PagedVariables<N>, options: NabuPagesOptions<N> = {}) {
  const signedIn = useSignedIn()
  const spec: PagedQuerySpec<PagedVariables<N>, PagedItem<N>, StandInScope<N>> = pagedQuerySpecs[name]
  const planned = spec.plan(variables)
  const standIn = useStandIn(spec.standInScopeOf(variables), options.standsInWhileUnchanged)
  const usePaged = (spec.transport === 'continuation' ? useGolemContinuationQuery : useGolemInfiniteQuery) as typeof useGolemContinuationQuery
  const items = usePaged(planned.document, planned.variables, {
    enabled: signedIn && (options.enabled ?? true),
    placeholderData: standIn.placeholderData,
    select: (data) => data.pages.flatMap((page) => planned.map(page)),
    refetchInterval: ({ state }) => {
      if (state.data === undefined || spec.expiresAt === undefined) return false
      const expiresAt = spec.expiresAt(state.data.pages.flatMap((page) => planned.map(page)), state.dataUpdatedAt)
      return refreshDelayOf({ fetchedAt: state.dataUpdatedAt, expiresAt }, undefined, Date.now())
    },
  })
  useStandInSettling(standIn, items)
  const { fetchNextPage, isFetchingNextPage, hasNextPage, isPlaceholderData } = items
  const loadMore = useCallback(() => {
    if (!isFetchingNextPage) void fetchNextPage()
  }, [fetchNextPage, isFetchingNextPage])
  return { items, hasMore: hasNextPage && !isPlaceholderData, loadingMore: isFetchingNextPage, loadMore }
}

export function useNabuEveryPage<N extends PagedQueryName>(name: N, variables: PagedVariables<N>, enabled = true): QueryState<PagedItem<N>[]> {
  const { items, hasMore, loadingMore, loadMore } = useNabuPages(name, variables, { enabled })
  const listKey = JSON.stringify([name, variables ?? null])
  const [everyPageReadOf, setEveryPageReadOf] = useState<string | null>(null)
  const reading = items.isSuccess && hasMore
  const everyPageRead = items.isSuccess && !hasMore
  if (everyPageRead && everyPageReadOf !== listKey) setEveryPageReadOf(listKey)
  useEffect(() => {
    if (reading && !loadingMore) loadMore()
  }, [reading, loadingMore, loadMore])
  if (items.isError) return { isPending: false, isError: true, error: items.error, data: items.data, isPlaceholderData: false }
  if (items.isPending || (reading && everyPageReadOf !== listKey)) return { isPending: true, isError: false, error: null, data: undefined, isPlaceholderData: false }
  return { isPending: false, isError: false, error: null, data: items.data, isPlaceholderData: items.isPlaceholderData }
}

export function useNabuEvent(eventId: Uuid | null, viewedFrom: Uuid | null) {
  const signedIn = useSignedIn()
  const client = useGolemClient()
  const planned = pagedQuerySpecs.transactions.plan(eventVariablesOf(eventId, viewedFrom))
  return useGolemContinuationQuery(planned.document, planned.variables, {
    enabled: signedIn && eventId !== null,
    placeholderData: () => (eventId === null ? undefined : listedEventPage(client, eventId, viewedFrom)),
    select: (data) => data.pages.flatMap((page) => planned.map(page))[0] ?? null,
  })
}

export type QueryState<R> =
  | { isPending: true; isError: false; error: null; data: undefined; isPlaceholderData: false }
  | { isPending: false; isError: true; error: Error; data: R | undefined; isPlaceholderData: false }
  | { isPending: false; isError: false; error: null; data: R; isPlaceholderData: boolean }

export function useNabuMutation<N extends MutationName>(name: N) {
  const spec: MutationSpec<Mutations[N]['variables'], Mutations[N]['result']> = mutationSpecs[name]
  const mutation = useGolemMutation(spec.document)
  const mutateAsync = (variables: Mutations[N]['variables']) => sendMutation(spec, mutation.mutateAsync, variables)
  return { status: mutation.status, isIdle: mutation.isIdle, isPending: mutation.isPending, error: mutation.error, mutateAsync }
}

export function viewOf<R, T extends object>(result: QueryState<R>, map: (data: R) => T | null): ViewState<T> {
  if (result.isPending) return { state: 'loading' }
  if (!result.isError) {
    const mapped = map(result.data)
    if (!result.isPlaceholderData) return mapped === null ? { state: 'empty' } : { state: 'ready', ...mapped }
    return mapped === null ? { state: 'loading' } : { state: 'ready', ...mapped, updating: true }
  }
  const failure = failureOf(result.error)
  if (failure.kind === 'unauthorized') return { state: 'unauthorized' }
  const shown = result.data === undefined ? null : map(result.data)
  return shown === null ? { state: 'error', failure } : { state: 'ready', ...shown, refreshFailure: failure }
}
