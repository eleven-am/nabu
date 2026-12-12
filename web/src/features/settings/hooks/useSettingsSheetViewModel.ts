import { useCallback, useMemo, type FormEvent } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { categoryColors } from '@/lib/contract/types'
import { useNabuEveryPage, useNabuMutation, useNabuQuery } from '@/lib/data/hooks'
import { session } from '@/lib/session/session'
import { colorOf } from '@/features/categories/catalogue'
import { formatInviteCode } from '@/lib/invite/code'
import { confirmationOf } from '@/lib/password/confirmation'
import { mailSettingsInputOf } from '@/features/configuration/data/mailSettings'
import { useDismissWhenGone } from '@/ui/hooks/useDismissWhenGone'
import { categoryChangeOf, isUnchanged } from '../data/categoryEdit'
import { settingsSeedOf } from '../data/sheetSeed'
import { useSettingsSheetActions, useSettingsSheetState, type SettingsEdit, type SettingsSheetState } from '../state/sheet'
import type { Landing } from '@/ui/state/actionSheet'

const titles = { none: '', category: 'Category', apiKey: 'New API key', invite: 'New invite', credentials: 'Bank credentials', password: 'Change password', email: 'Your email', mail: 'Mail server', logos: 'Merchant logos', descriptor: 'Payee names' }

export function useSettingsSheetViewModel() {
  const state = useSettingsSheetState()
  const actions = useSettingsSheetActions()
  const categories = useNabuEveryPage('categories', undefined, state.kind === 'category' && state.categoryId !== null)
  const viewer = useNabuQuery('viewer', undefined, state.kind === 'email')
  const mail = useNabuQuery('mailSettings', undefined, state.kind === 'mail')
  const credentials = useNabuQuery('bankingCredentials', undefined, state.kind === 'credentials')
  const navigate = useNavigate()
  const createCategory = useNabuMutation('createCategory')
  const updateCategory = useNabuMutation('updateCategory')
  const createKey = useNabuMutation('createApiKey')
  const createInvite = useNabuMutation('createInvite')
  const inviteFormat = useNabuQuery('inviteCodeFormat', undefined).data ?? null
  const setCredentials = useNabuMutation('setBankingCredentials')
  const changePassword = useNabuMutation('changePassword')
  const setEmail = useNabuMutation('setMyEmail')
  const saveMail = useNabuMutation('updateMailSettings')
  const saveLogos = useNabuMutation('updateLogoSettings')
  const saveDescriptor = useNabuMutation('updateDescriptorSettings')

  const seed = useMemo(
    () =>
      settingsSeedOf(state.kind, state.categoryId, {
        categories: categories.isPending ? undefined : (categories.data ?? []),
        viewer: viewer.isPending ? undefined : (viewer.data ?? null),
        mail: mail.isPending ? undefined : (mail.data ?? null),
        credentials: credentials.isPending ? undefined : (credentials.data ?? []),
      }),
    [state.kind, state.categoryId, categories.isPending, categories.data, viewer.isPending, viewer.data, mail.isPending, mail.data, credentials.isPending, credentials.data],
  )
  useDismissWhenGone(state.kind === 'category' && state.categoryId !== null && !categories.isPending && !categories.isError && seed === null, actions.close)
  const form = useMemo<SettingsSheetState>(() => (state.seeded || seed === null ? state : { ...state, ...seed }), [state, seed])
  const canSave = form.kind !== 'password' || confirmationOf(form.newPassword, form.confirmPassword).matches
  const edit = useCallback((patch: SettingsEdit) => actions.edit(patch, seed ?? {}), [actions, seed])

  const saveCategory = useCallback(async (): Promise<Landing> => {
    if (form.categoryId === null || form.original === null) {
      await createCategory.mutateAsync({ name: form.name, color: form.color })
      return actions.close
    }
    const change = categoryChangeOf({ categoryId: form.categoryId, original: form.original, name: form.name, color: form.color })
    if (isUnchanged(change)) return actions.close
    await updateCategory.mutateAsync(change)
    return actions.close
  }, [form, actions, createCategory, updateCategory])

  const save = useCallback((): Promise<void> => {
    switch (form.kind) {
      case 'none':
        return Promise.resolve()
      case 'category':
        return actions.submit(saveCategory)
      case 'apiKey':
        return actions.submit(async () => {
          const result = await createKey.mutateAsync({ name: form.name, scope: form.scope, expiresInDays: Number(form.days) })
          return () => actions.reveal(result.key)
        })
      case 'invite':
        return actions.submit(async () => {
          const result = await createInvite.mutateAsync({ email: form.email.trim(), expiresInDays: Number(form.days) })
          return () => actions.reveal(inviteFormat ? formatInviteCode(result.code, inviteFormat) : result.code, result.emailed)
        })
      case 'credentials':
        return actions.submitSaying(() => setCredentials.mutateAsync({ appID: form.appId, privateKeyPem: form.pem }), 'Bank credentials saved')
      case 'email':
        return actions.submitSaying(() => setEmail.mutateAsync({ email: form.email.trim() }), 'Email saved')
      case 'mail':
        return actions.submitSaying(
          () => saveMail.mutateAsync(mailSettingsInputOf(form)),
          'Mail server saved',
        )
      case 'logos':
        return actions.submitSaying(() => saveLogos.mutateAsync({ apiKey: form.logoKey.trim() }), 'Merchant logos are on. They fill in after the next sync.')
      case 'descriptor':
        return actions.submitSaying(() => saveDescriptor.mutateAsync({ apiKey: form.descriptorKey.trim() }), 'Payee names are on. They fill in after the next sync.')
      case 'password':
        return actions.submit(async () => {
          await changePassword.mutateAsync({ currentPassword: form.currentPassword, newPassword: form.newPassword })
          return async () => {
            actions.close()
            session.expire()
            await navigate({ to: '/login' })
          }
        })
    }
  }, [saveCategory, form, actions, createKey, createInvite, inviteFormat, setCredentials, changePassword, setEmail, saveMail, saveLogos, saveDescriptor, navigate])

  const submit = useCallback(
    (event: FormEvent) => {
      event.preventDefault()
      if (canSave) void save()
    },
    [canSave, save],
  )

  return {
    ...form,
    title: form.kind === 'category' && form.categoryId === null ? 'New category' : titles[form.kind],
    open: form.kind !== 'none' && (form.seeded || seed !== null),
    palette: categoryColors.map((color) => ({ value: color, swatch: colorOf(color) })),
    dismissible: !form.busy || form.stalled,
    canSave,
    edit,
    close: actions.close,
    submit,
  }
}
