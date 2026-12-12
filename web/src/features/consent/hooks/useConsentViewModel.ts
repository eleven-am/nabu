import { useCallback, useMemo } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { useMutation, useQuery } from '@tanstack/react-query'
import type { Scope } from '@/lib/contract/types'
import { viewOf } from '@/lib/data/hooks'
import { consentRequest, decideConsent } from '@/lib/golem/consentHttp'
import { failureOf } from '@/lib/data/operations'
import { useSessionState } from '@/lib/session/session'
import { failureText } from '@/lib/announce/failureText'
import { signInHref } from '@/lib/routing/redirect'
import { useConsentChoiceActions, useConsentChoiceState } from '../state/choice'

const route = getRouteApi('/consent')

export function useConsentViewModel() {
  const search = route.useSearch()
  const signedIn = useSessionState((state) => state.status === 'signedIn')
  const username = useSessionState((state) => state.viewer?.username ?? '')
  const request = useQuery({ queryKey: ['consentRequest', search.request], queryFn: () => consentRequest(search.request) })
  const choice = useConsentChoiceState()
  const actions = useConsentChoiceActions()
  const decide = useMutation({ mutationFn: ({ approve, scope }: { approve: boolean; scope: Scope }) => decideConsent(search.request, approve, scope) })

  const view = useMemo(() => viewOf(request, (data) => ({ request: data, scope: choice.scope ?? data.requestedScope, canWrite: data.requestedScope === 'read_write' })), [request, choice.scope])

  const finish = useCallback(
    async (approve: boolean) => {
      if (view.state !== 'ready') return
      actions.begin(approve ? 'approve' : 'deny')
      try {
        const result = await decide.mutateAsync({ approve, scope: view.scope })
        window.location.assign(result.redirectTo)
      } catch (error) {
        actions.fail(failureText(failureOf(error), 'Your answer could not be saved. Try again.', { notFound: 'This request has expired. Start again from the app.' }))
      }
    },
    [view, actions, decide],
  )

  return {
    view,
    signedIn,
    username,
    signInHref: signInHref(`/consent?request=${encodeURIComponent(search.request)}`),
    deciding: choice.deciding,
    error: choice.error,
    choose: actions.choose,
    approve: useCallback(() => finish(true), [finish]),
    deny: useCallback(() => finish(false), [finish]),
  }
}
