import { useCallback } from 'react'
import type { SetupStatus } from '@/lib/contract/types'
import { sessionEndedText } from '@/lib/announce/failureText'
import { useSessionState, type SessionState } from '@/lib/session/session'
import { leaveTo } from '@/lib/session/navigation'
import { ssoErrorText, type SsoError } from '../data/ssoError'
import { useSsoNoticeActions, useSsoNoticeState } from '../state/SsoNotice'

function noticeOf(error: SsoError | null, status: SessionState['status']) {
  if (error !== null) return ssoErrorText(error)
  return status === 'expired' ? sessionEndedText : null
}

export function useSsoSignInViewModel(setup: SetupStatus) {
  const status = useSessionState((session) => session.status)
  const { error } = useSsoNoticeState()
  const { clear } = useSsoNoticeActions()
  const { signInUrl } = setup

  const signIn = useCallback(() => {
    if (signInUrl === null) return
    clear()
    leaveTo(signInUrl)
  }, [signInUrl, clear])

  return {
    providerName: setup.providerName ?? 'your identity provider',
    canSignIn: signInUrl !== null,
    notice: noticeOf(error, status),
    signIn,
  }
}
