import { useCallback, type FormEvent } from 'react'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useNabuMutation } from '@/lib/data/hooks'
import { failureOf } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { mailSettingsInputOf } from '@/features/configuration/data/mailSettings'
import { useSessionActions } from '@/lib/session/session'
import { confirmationOf } from '@/lib/password/confirmation'
import { useSetupFormActions, useSetupFormState } from '../state/setupForm'

const route = getRouteApi('/setup')

export const setupSteps = ['account', 'bank', 'mail', 'connect'] as const
export type SetupStep = (typeof setupSteps)[number]

export function useSetupViewModel() {
  const { step } = route.useSearch()
  const navigate = useNavigate()
  const form = useSetupFormState()
  const actions = useSetupFormActions()
  const { signUp } = useSessionActions()
  const saveCredentials = useNabuMutation('setBankingCredentials')
  const saveMail = useNabuMutation('updateMailSettings')

  const canSubmit = !form.busy && (step !== 'account' || confirmationOf(form.password, form.confirmation).matches)

  const goTo = useCallback((next: SetupStep) => void navigate({ to: '/setup', search: { step: next } }), [navigate])

  const attempt = useCallback(
    async (work: () => Promise<void>) => {
      actions.begin()
      try {
        await work()
        actions.done()
      } catch (error) {
        actions.fail(failureText(failureOf(error), 'That did not work. Try again.'))
      }
    },
    [actions],
  )

  const submit = useCallback(
    (event: FormEvent) => {
      event.preventDefault()
      if (!canSubmit) return
      void attempt(async () => {
        if (step === 'account') {
          await signUp(form.email.trim(), form.username, form.password, null)
          goTo('bank')
        } else if (step === 'bank') {
          await saveCredentials.mutateAsync({ appID: form.appId, privateKeyPem: form.pem })
          goTo('mail')
        } else if (step === 'mail') {
          await saveMail.mutateAsync(mailSettingsInputOf(form))
          goTo('connect')
        } else {
          await navigate({ to: '/', search: { connectSheet: true } })
        }
      })
    },
    [canSubmit, attempt, step, signUp, form, goTo, saveCredentials, saveMail, navigate],
  )

  const skip = useCallback(() => {
    if (step === 'bank') goTo('mail')
    else if (step === 'mail') goTo('connect')
    else void navigate({ to: '/' })
  }, [step, goTo, navigate])

  return {
    step,
    index: setupSteps.indexOf(step) + 1,
    total: setupSteps.length,
    form,
    canSkip: step !== 'account',
    canSubmit,
    edit: actions.edit,
    submit,
    skip,
  }
}
