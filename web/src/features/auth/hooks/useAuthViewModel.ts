import { useCallback, type FormEvent } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { failureOf } from '@/lib/data/operations'
import { failureText, sessionEndedText, unreachableText } from '@/lib/announce/failureText'
import { useSessionActions, useSessionState, type SessionState } from '@/lib/session/session'
import { useNabuQuery } from '@/lib/data/hooks'
import { formatInviteCode } from '@/lib/invite/code'
import { confirmationOf } from '@/lib/password/confirmation'
import { localPathOr } from '@/lib/routing/redirect'
import { useCredentialsFormActions, useCredentialsFormState } from '../state/CredentialsForm'

function sessionNotice(mode: 'signIn' | 'signUp', status: SessionState['status']) {
  if (status === 'unreachable') return unreachableText
  if (mode === 'signIn' && status === 'expired') return sessionEndedText
  return null
}

export function useAuthViewModel(mode: 'signIn' | 'signUp', redirect: string | undefined, invite: string | undefined) {
  const state = useCredentialsFormState()
  const actions = useCredentialsFormActions()
  const { signIn, signUp } = useSessionActions()
  const navigate = useNavigate()
  const status = useSessionState((session) => session.status)
  const format = useNabuQuery('inviteCodeFormat', undefined, mode === 'signUp').data ?? null
  const codeOf = useCallback((typed: string) => (format === null ? typed : formatInviteCode(typed, format)), [format])
  const inviteCode = codeOf(state.inviteCode || invite || '')
  const confirmed = mode === 'signIn' || confirmationOf(state.password, state.confirmation).matches
  const canSubmit = state.username.trim().length > 0 && state.password.length > 0 && (mode === 'signIn' || state.email.trim().length > 0) && confirmed && !state.busy

  const submit = useCallback(
    async (event: FormEvent) => {
      event.preventDefault()
      if (!canSubmit) return
      actions.begin()
      try {
        if (mode === 'signIn') await signIn(state.username, state.password)
        else await signUp(state.email.trim(), state.username, state.password, inviteCode || null)
        actions.clear()
        await navigate({ to: localPathOr(redirect, '/') })
      } catch (error) {
        actions.fail(failureText(failureOf(error), 'nabu could not sign you in right now.'))
      }
    },
    [canSubmit, actions, mode, signIn, signUp, state.email, state.username, state.password, inviteCode, navigate, redirect],
  )

  return {
    mode,
    email: state.email,
    username: state.username,
    password: state.password,
    confirmation: state.confirmation,
    inviteCode,
    error: state.error,
    notice: sessionNotice(mode, status),
    busy: state.busy,
    canSubmit,
    setEmail: actions.setEmail,
    setUsername: actions.setUsername,
    setPassword: actions.setPassword,
    setConfirmation: actions.setConfirmation,
    setInviteCode: useCallback((typed: string) => actions.setInviteCode(codeOf(typed)), [actions, codeOf]),
    submit,
  }
}
