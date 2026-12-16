import { createRouter } from '@tanstack/react-router'
import { routeTree } from './routeTree.gen'
import type { SetupStatus } from '@/lib/contract/types'
import { session, type SessionState } from '@/lib/session/session'
import { failureOf } from '@/lib/golem/failures'
import { golem } from '@/lib/golem/client'
import { loadBootstrap, prefetchPages, prefetchQuery } from '@/lib/data/queries'
import type { PagedQueryName, PagedVariables, PlainQueryName, Queries } from '@/lib/data/operations'
import { Pending } from '@/ui/Pending'
import { sheetRoute } from '@/ui/sheetRoute'

interface Arrival {
  session: SessionState
  setup: SetupStatus | null
  gateRefused: boolean
}

async function arrival(): Promise<Arrival> {
  const state = await session.resolve()
  if (state.status === 'unreachable') return { session: state, setup: null, gateRefused: false }
  try {
    const { setup } = await loadBootstrap()
    return { session: state, setup, gateRefused: false }
  } catch (error) {
    if (failureOf(error).kind !== 'unauthorized') throw error
    return { session: state, setup: null, gateRefused: true }
  }
}

const prefetch = {
  query: <N extends PlainQueryName>(name: N, variables: Queries[N]['variables']) => prefetchQuery(golem, name, variables),
  pages: <N extends PagedQueryName>(name: N, variables: PagedVariables<N>) => prefetchPages(golem, name, variables),
}

export interface RouterContext {
  session: typeof session
  arrival: typeof arrival
  prefetch: typeof prefetch
}

export const router = createRouter({
  routeTree,
  context: { session, arrival, prefetch },
  defaultPreload: 'intent',
  defaultPendingComponent: Pending,
  defaultPendingMs: 120,
  scrollRestoration: true,
})

sheetRoute.attach(router)

function guardsRecheck(previous: SessionState['status'], next: SessionState['status']) {
  if (previous === 'unreachable') return true
  return previous !== 'unknown' && (next === 'expired' || next === 'signedOut')
}

let followedStatus = session.current().status
session.subscribe((state) => {
  const previous = followedStatus
  followedStatus = state.status
  if (previous !== state.status && guardsRecheck(previous, state.status)) void router.invalidate()
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

