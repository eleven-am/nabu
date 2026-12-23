import { useCallback, useEffect, useMemo } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { useMutation } from '@tanstack/react-query'
import { failureText } from '@/lib/announce/failureText'
import { failureOf } from '@/lib/data/operations'
import { signInHref } from '@/lib/routing/redirect'
import { useSessionState } from '@/lib/session/session'
import { abandonBankConnection, bankCallbackHref, completeBankConnection, type BankCallback } from '../data/callback'

const route = getRouteApi('/bank-callback')

export type BankCallbackView =
  | { stage: 'incomplete' }
  | { stage: 'signedOut'; signInHref: string }
  | { stage: 'ready'; username: string; finishing: boolean; error: string | null }
  | { stage: 'connected' }

export function useBankCallbackViewModel() {
  const search = route.useSearch()
  const signedIn = useSessionState((session) => session.status === 'signedIn')
  const username = useSessionState((session) => session.viewer?.username ?? '')
  const completion = useMutation({ mutationFn: completeBankConnection })
  const abandonment = useMutation({ mutationFn: abandonBankConnection })
  const callback = useMemo<BankCallback | null>(() => (search.state !== undefined && search.code !== undefined ? { state: search.state, code: search.code } : null), [search.state, search.code])

  const { mutate: abandon } = abandonment
  const abandonedState = signedIn && search.code === undefined ? search.state : undefined
  useEffect(() => {
    if (abandonedState !== undefined) abandon(abandonedState)
  }, [abandonedState, abandon])

  const view = useMemo<BankCallbackView>(() => {
    if (callback === null) return { stage: 'incomplete' }
    const failure = completion.error === null ? null : failureOf(completion.error)
    if (!signedIn || failure?.kind === 'unauthorized') return { stage: 'signedOut', signInHref: signInHref(bankCallbackHref(callback)) }
    if (completion.isSuccess) return { stage: 'connected' }
    const error = failure === null ? null : failureText(failure, 'nabu could not finish connecting your bank. Start again from nabu.')
    return { stage: 'ready', username, finishing: completion.isPending, error }
  }, [callback, completion.error, completion.isSuccess, completion.isPending, signedIn, username])

  const { mutate } = completion
  const finish = useCallback(() => {
    if (callback !== null) mutate(callback)
  }, [callback, mutate])

  return { view, finish }
}
