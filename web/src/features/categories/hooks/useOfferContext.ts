import { useMemo } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { useSessionState } from '@/lib/session/session'
import type { OfferContext } from '../state/similarOffer'

export function useOfferContext(): OfferContext {
  const username = useSessionState((state) => state.viewer?.username ?? '')
  const pathname = useRouterState({ select: (state) => state.location.pathname })
  return useMemo(() => ({ username, pathname }), [username, pathname])
}
