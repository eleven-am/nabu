import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import { failureOf, isTransient, retryDelayOf } from './failures'
import { reportUnauthorized } from './unauthorized'
import { createExecutor } from './executor'

function reportIfUnauthorized(error: unknown) {
  if (failureOf(error).kind === 'unauthorized') reportUnauthorized()
}

export const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError: reportIfUnauthorized }),
  mutationCache: new MutationCache({ onError: reportIfUnauthorized }),
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      refetchOnWindowFocus: true,
      retry: (count, error) => count < 2 && isTransient(error),
      retryDelay: retryDelayOf,
    },
  },
})

async function fetchReportingRefusals(input: Parameters<typeof fetch>[0], init?: RequestInit) {
  const response = await globalThis.fetch(input, init)
  if (response.status === 401) reportUnauthorized()
  return response
}

export const golem = createExecutor(queryClient, new URL('/graphql', location.origin).href, { fetch: fetchReportingRefusals })

golem.live.start()
golem.transport.onStatus((status) => {
  if (status === 'unauthenticated') reportUnauthorized()
})
