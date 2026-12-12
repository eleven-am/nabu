import { useMemo } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { useNabuEveryPage, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { useSessionState } from '@/lib/session/session'
import { toAttention, toHoldingSelection } from '../data/mappers'

const route = getRouteApi('/_app/')

export function useOverviewViewModel() {
  const search = route.useSearch()
  const holdings = useNabuQuery('holdings', undefined)
  const attention = useNabuEveryPage('attention', undefined)
  const availability = useNabuQuery('syncAvailability', {})
  const isAdmin = useSessionState((state) => state.viewer?.role === 'admin')

  const holdingsView = useMemo(() => viewOf(holdings, (data) => toHoldingSelection(data, search.currency)), [holdings, search.currency])
  const notice = useMemo(() => viewOf(attention, toAttention), [attention])

  const firstStep = availability.data?.state === 'no_credentials' ? (isAdmin ? ('credentials' as const) : ('askAdmin' as const)) : ('bank' as const)

  return { holdings: holdingsView, notice, firstStep }
}
