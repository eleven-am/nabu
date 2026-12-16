import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { useNow } from '@/lib/clock/clock'
import { useNavigate } from '@tanstack/react-router'
import { useSessionActions, useSessionState } from '@/lib/session/session'
import { announceOutcome } from '@/lib/announce/outcome'
import { byName, labelOf } from '@/features/categories/catalogue'
import type { Uuid } from '@/lib/contract/types'
import { useSettingsSheetActions } from '../state/sheet'
import { grantRowsOf, inviteRowsOf, keyRowsOf, listOf, payeeNamesOf } from '../data/sections'

export function useSettingsSectionsViewModel() {
  const now = useNow()
  const navigate = useNavigate()
  const { signOut } = useSessionActions()
  const isAdmin = useSessionState((state) => state.viewer?.role === 'admin')
  const categories = useNabuPages('categories', undefined)
  const managesCredentials = useNabuQuery('bootstrap', undefined).data?.setup.authMode === 'builtin'
  const grants = useNabuPages('oauthGrants', undefined, { enabled: managesCredentials })
  const keys = useNabuPages('apiKeys', undefined, { enabled: managesCredentials })
  const invites = useNabuPages('invites', undefined, { enabled: isAdmin && managesCredentials })
  const credentials = useNabuQuery('bankingCredentials', undefined, isAdmin)
  const viewer = useNabuQuery('viewer', undefined)
  const mail = useNabuQuery('mailSettings', undefined, isAdmin)
  const logos = useNabuQuery('logoSettings', undefined, isAdmin)
  const saveLogos = useNabuMutation('updateLogoSettings')
  const descriptor = useNabuQuery('descriptorSettings', undefined, isAdmin)
  const saveDescriptor = useNabuMutation('updateDescriptorSettings')
  const sendTest = useNabuMutation('sendTestEmail')
  const notifications = useNabuQuery('notificationPreferences', undefined)
  const saveNotifications = useNabuMutation('updateNotificationPreferences')
  const revokeGrant = useNabuMutation('revokeOAuthGrant')
  const revokeKey = useNabuMutation('revokeApiKey')
  const revokeInvite = useNabuMutation('revokeInvite')
  const deleteCategory = useNabuMutation('deleteCategory')
  const sheet = useSettingsSheetActions()

  const categoryList = useMemo(() => viewOf(categories.items, (data) => ({ rows: byName(data).map((category) => ({ ...category, label: labelOf(category) })) })), [categories.items])
  const grantList = useMemo(() => viewOf(grants.items, (data) => listOf(grantRowsOf(data, now))), [grants.items, now])
  const keyList = useMemo(() => viewOf(keys.items, (data) => listOf(keyRowsOf(data, now))), [keys.items, now])
  const inviteList = useMemo(() => viewOf(invites.items, (data) => listOf(inviteRowsOf(data, now))), [invites.items, now])
  const emailView = useMemo(() => viewOf(viewer, (data) => (data === null ? null : { address: data.email })), [viewer])
  const mailView = useMemo(() => viewOf(mail, (data) => ({ server: data })), [mail])
  const bankingView = useMemo(() => viewOf(credentials, (data) => ({ appId: data[0]?.appID ?? null })), [credentials])
  const logosView = useMemo(() => viewOf(logos, (data) => ({ on: data.configured })), [logos])
  const payeeNamesView = useMemo(() => viewOf(descriptor, payeeNamesOf), [descriptor])
  const notificationsView = useMemo(() => viewOf(notifications, (data) => ({ priceAlertEmails: data.priceAlertEmails })), [notifications])

  const removeCategory = useCallback(
    (id: Uuid, name: string) => announceOutcome(() => deleteCategory.mutateAsync({ id }), { success: `${name} removed. Its transactions are uncategorised.`, failure: `${name} could not be removed` }),
    [deleteCategory],
  )

  const testMail = useCallback(() => announceOutcome(() => sendTest.mutateAsync(undefined), { success: 'Test email sent', failure: 'The test email could not be sent' }), [sendTest])

  const setPriceAlertEmails = useCallback(
    (on: boolean) =>
      announceOutcome(() => saveNotifications.mutateAsync({ priceAlertEmails: on }), { success: on ? 'Price rise emails are on' : 'Price rise emails are off', failure: 'The email setting could not be saved' }),
    [saveNotifications],
  )

  const handleSignOut = useCallback(async () => {
    if ((await signOut()) === 'signedOut') await navigate({ to: '/login' })
  }, [signOut, navigate])

  return {
    signOut: handleSignOut,
    email: emailView,
    mail: mailView,
    editEmail: useCallback(() => sheet.open('email'), [sheet]),
    editMail: useCallback(() => sheet.open('mail'), [sheet]),
    testMail,
    logos: logosView,
    addLogoKey: useCallback(() => sheet.open('logos'), [sheet]),
    turnOffLogos: useCallback(() => announceOutcome(() => saveLogos.mutateAsync({ apiKey: null }), { success: 'Merchant logos are off', failure: 'Merchant logos could not be turned off' }), [saveLogos]),
    payeeNames: payeeNamesView,
    addDescriptorKey: useCallback(() => sheet.open('descriptor'), [sheet]),
    turnOffPayeeNames: useCallback(
      () => announceOutcome(() => saveDescriptor.mutateAsync({ apiKey: null }), { success: 'Payee names from DescriptorAPI are off', failure: 'Payee names could not be turned off' }),
      [saveDescriptor],
    ),
    testingMail: sendTest.isPending,
    notifications: notificationsView,
    setPriceAlertEmails,
    isAdmin,
    managesCredentials,
    categories: categoryList,
    hasMoreCategories: categories.hasMore,
    loadingMoreCategories: categories.loadingMore,
    loadMoreCategories: categories.loadMore,
    grants: grantList,
    hasMoreGrants: grants.hasMore,
    loadingMoreGrants: grants.loadingMore,
    loadMoreGrants: grants.loadMore,
    keys: keyList,
    hasMoreKeys: keys.hasMore,
    loadingMoreKeys: keys.loadingMore,
    loadMoreKeys: keys.loadMore,
    invites: inviteList,
    hasMoreInvites: invites.hasMore,
    loadingMoreInvites: invites.loadingMore,
    loadMoreInvites: invites.loadMore,
    banking: bankingView,
    newCategory: useCallback(() => sheet.open('newCategory'), [sheet]),
    editCategory: useCallback((id: Uuid) => sheet.open(id), [sheet]),
    removeCategory,
    revokeGrant: useCallback((id: Uuid) => announceOutcome(() => revokeGrant.mutateAsync({ id }), { success: 'App disconnected', failure: 'The app could not be disconnected' }), [revokeGrant]),
    revokeKey: useCallback((id: Uuid) => announceOutcome(() => revokeKey.mutateAsync({ id }), { success: 'API key revoked', failure: 'The key could not be revoked' }), [revokeKey]),
    revokeInvite: useCallback((id: Uuid) => announceOutcome(() => revokeInvite.mutateAsync({ id }), { success: 'Invite revoked', failure: 'The invite could not be revoked' }), [revokeInvite]),
    newKey: useCallback(() => sheet.open('apiKey'), [sheet]),
    newInvite: useCallback(() => sheet.open('invite'), [sheet]),
    replaceCredentials: useCallback(() => sheet.open('credentials'), [sheet]),
    changePassword: useCallback(() => sheet.open('password'), [sheet]),
  }
}
