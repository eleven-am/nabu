import { useCallback, useMemo } from 'react'
import { useRouterState } from '@tanstack/react-router'
import { useNabuEvent, useNabuEveryPage, useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { useDismissWhenGone } from '@/ui/hooks/useDismissWhenGone'
import { categoryOptionsOf, labelOf } from '@/features/categories/catalogue'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import type { CategoryScope, RecurringFrequency, Uuid } from '@/lib/contract/types'
import { useMerchantAssignment } from '@/features/categories/hooks/useMerchantAssignment'
import { useSimilarOfferActions } from '@/features/categories/state/similarOffer'
import { noLongerRecurring, recurringAgain, seriesDetailOf } from '@/features/recurring/data/mappers'
import { formatMoney } from '@/lib/money/format'
import { receiptUrl } from '@/lib/download/documentLinks'
import { reasonHint } from '../data/reasons'
import { bankLineOf, toAccountOptions, toRow } from '../data/mappers'
import { viewedAccountOf } from '../data/search'
import { useTransactionSheetActions, useTransactionSheetState } from '../state/sheet'

const reasonSource = { manual: 'set for this payment only', merchantHistory: 'set for every payment to this payee' } as const

function sourceOf(reason: string) {
  return reason === 'manual' || reason === 'merchantHistory' ? reasonSource[reason] : 'set automatically'
}

export function useTransactionSheetViewModel() {
  const sheet = useTransactionSheetState()
  const actions = useTransactionSheetActions()
  const shown = sheet.eventId !== null
  const viewedAccount = useRouterState({ select: (state) => viewedAccountOf(state.location) })
  const event = useNabuEvent(sheet.eventId, viewedAccount)
  const categories = useNabuEveryPage('categories', undefined, shown)
  const ownSeries = useNabuQuery('recurringSeriesOfEvent', { eventId: sheet.eventId ?? ('' as Uuid) }, shown)
  const accountOptions = useNabuEveryPage('accountOptions', undefined, shown)
  const bankLines = useNabuPages('eventRecords', { eventId: sheet.eventId ?? ('' as Uuid) }, { enabled: shown })
  const assign = useNabuMutation('assignCategory')
  const { assignMerchant } = useMerchantAssignment()
  const { retire } = useSimilarOfferActions()
  const reset = useNabuMutation('resetCategory')
  const mark = useNabuMutation('markRecurring')
  const dismiss = useNabuMutation('dismissRecurring')
  const restore = useNabuMutation('restoreRecurring')
  const setWebsite = useNabuMutation('setMerchantWebsite')
  const split = useNabuMutation('splitRecord')
  const markMove = useNabuMutation('markMove')
  const markNotMove = useNabuMutation('markNotMove')
  const markRefund = useNabuMutation('markRefund')
  const markIncome = useNabuMutation('markIncome')
  const notSamePayee = useNabuMutation('notSamePayee')
  const today = localDayIso(useNow())

  const found = shown ? (event.data ?? null) : null
  const row = useMemo(() => (found !== null ? toRow(found) : null), [found])
  const lines = useMemo(() => viewOf(bankLines.items, (data) => (data.length === 0 ? null : { lines: data.map(bankLineOf) })), [bankLines.items])
  useDismissWhenGone(shown && event.isSuccess && !event.isPlaceholderData && event.data === null, actions.close)
  const open = row !== null
  const sheetScope = sheet.scope ?? (row?.filedByPayee ? 'payee' : 'event')
  const scope = useMemo<CategoryScope | null>(() => {
    if (!row) return null
    return sheetScope === 'payee' && row.filedByPayee && row.payeeKey ? { payeeKey: row.payeeKey } : { eventId: row.id }
  }, [row, sheetScope])

  const options = useMemo(() => categoryOptionsOf(categories.data ?? [], row?.category?.id ?? null), [categories.data, row])

  const accounts = useMemo(() => toAccountOptions(accountOptions.data ?? []).filter((account) => account.id !== row?.accountId), [accountOptions.data, row])

  const seriesView = useMemo(() => viewOf(ownSeries, (entry) => (entry ? { series: seriesDetailOf(entry, today) } : null)), [ownSeries, today])
  const memberOf = seriesView.state === 'ready' ? seriesView.series : null
  const canMarkRecurring = row?.recurringOffer.canMark ?? false
  const trackFrequency = row?.recurringOffer.trackSeparately ?? null
  const trackablePrice = useMemo(() => (row && trackFrequency ? formatMoney(row.amount, row.currency) : null), [row, trackFrequency])

  const { runSaying, submitSaying } = actions

  const retiringOffer = useCallback(
    (work: () => Promise<unknown>) => async () => {
      await work()
      if (row?.payeeKey) retire(row.payeeKey)
    },
    [row, retire],
  )

  const receipt = useMemo(() => (row ? receiptUrl(row.id) : null), [row])

  const target = scope?.payeeKey !== undefined ? `every ${row?.name ?? ''} payment` : 'this payment'
  const face = row?.faceRecordId as Uuid | undefined
  const moneyIn = row?.kind === 'income' || row?.kind === 'refund'

  return {
    open,
    row,
    receiptUrl: receipt,
    busy: sheet.busy,
    stalled: sheet.stalled,
    failure: sheet.failure,
    scope: sheetScope,
    canUsePayee: row?.filedByPayee ?? false,
    canUncategorise: sheetScope === 'event' || !row?.filedByPayee,
    categorised: row?.kind !== 'move',
    current: row ? { ...labelOf(row.category), source: sourceOf(row.categoryReason), hint: reasonHint(row.categoryReason) } : null,
    options,
    accounts,
    lines,
    hasMoreLines: bankLines.hasMore,
    loadingMoreLines: bankLines.loadingMore,
    loadMoreLines: bankLines.loadMore,
    move: sheet.move,
    moneyIn,
    recurring: seriesView,
    trackablePrice,
    canMarkRecurring,
    website: sheet.website,
    editWebsite: actions.editWebsite,
    saveWebsite: useCallback(() => row?.payeeKey && submitSaying(() => setWebsite.mutateAsync({ merchantKey: row.payeeKey as string, domain: sheet.website?.trim() || null }), sheet.website?.trim() ? `Looking up the logo for ${row.name}` : `Website cleared for ${row.name}`), [row, submitSaying, setWebsite, sheet.website]),
    setScope: actions.setScope,
    chooseMove: actions.chooseMove,
    refineMove: actions.refineMove,
    close: actions.close,
    assign: useCallback(
      (categoryId: Uuid) => {
        if (!scope) return
        const category = options.find((option) => option.id === categoryId)
        const { payeeKey } = scope
        if (payeeKey !== undefined && category) return runSaying(() => assignMerchant(payeeKey, category), `Moved ${target}`)
        return runSaying(retiringOffer(() => assign.mutateAsync({ scope, categoryId })), `Moved ${target}`)
      },
      [scope, options, runSaying, retiringOffer, assign, assignMerchant, target],
    ),
    uncategorise: useCallback(() => row && runSaying(retiringOffer(() => assign.mutateAsync({ scope: { eventId: row.id }, categoryId: null })), 'This payment is now uncategorised'), [row, runSaying, retiringOffer, assign]),
    resetToAutomatic: useCallback(() => scope && runSaying(retiringOffer(() => reset.mutateAsync({ scope })), `${target[0]?.toUpperCase()}${target.slice(1)} is automatic again`), [scope, runSaying, retiringOffer, reset, target]),
    markRecurring: useCallback((frequency: RecurringFrequency) => row && runSaying(() => mark.mutateAsync({ eventId: row.id, frequency, pricing: null }), `${row.name} is now recurring`), [row, runSaying, mark]),
    trackAtThisPrice: useCallback(
      () => row && trackFrequency && trackablePrice && runSaying(() => mark.mutateAsync({ eventId: row.id, frequency: trackFrequency, pricing: 'fixed' }), `${row.name} is now recurring at ${trackablePrice}`),
      [row, trackFrequency, trackablePrice, runSaying, mark],
    ),
    dismissRecurring: useCallback(() => {
      if (!memberOf) return
      const outcome = noLongerRecurring(memberOf.name)
      return runSaying(() => dismiss.mutateAsync({ seriesId: memberOf.id }), outcome.success, outcome.failure)
    }, [memberOf, runSaying, dismiss]),
    restoreRecurring: useCallback(() => {
      if (!memberOf) return
      const outcome = recurringAgain(memberOf.name)
      return runSaying(() => restore.mutateAsync({ seriesId: memberOf.id }), outcome.success, outcome.failure)
    }, [memberOf, runSaying, restore]),
    mergeWith: useCallback(() => {
      if (!row) return
      actions.startPicking('merge', row)
      actions.close()
    }, [row, actions]),
    samePayeeAs: useCallback(() => {
      if (!row) return
      actions.startPicking('samePayee', row)
      actions.close()
    }, [row, actions]),
    split: useCallback((lineId: Uuid) => runSaying(() => split.mutateAsync({ recordId: lineId }), 'That line now stands alone'), [runSaying, split]),
    keepSeparate: useCallback(() => face && runSaying(() => split.mutateAsync({ recordId: face }), 'Kept as a separate payment'), [face, runSaying, split]),
    confirmMove: useCallback(
      () => face && sheet.move && submitSaying(() => markMove.mutateAsync({ recordId: face, accountId: (sheet.move?.accountId || null) as Uuid | null, alwaysForPayee: sheet.move?.alwaysForPayee ?? false }), 'Marked as a move between your accounts'),
      [face, sheet.move, submitSaying, markMove],
    ),
    notAMove: useCallback(() => face && runSaying(() => markNotMove.mutateAsync({ recordId: face }), 'Marked as not a move'), [face, runSaying, markNotMove]),
    isRefund: useCallback(() => face && runSaying(() => markRefund.mutateAsync({ recordId: face }), 'Marked as a refund'), [face, runSaying, markRefund]),
    isIncome: useCallback(() => face && runSaying(() => markIncome.mutateAsync({ recordId: face }), 'Marked as income'), [face, runSaying, markIncome]),
    notSamePayee: useCallback(() => row?.payeeMerge && runSaying(() => notSamePayee.mutateAsync({ payeeKey: row.payeeMerge?.payeeKey as string }), 'Kept as a separate payee'), [row, runSaying, notSamePayee]),
  }
}
