import { useCallback, useMemo } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useNabuEveryPage, useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { FEED_PAGE_SIZE } from '@/lib/data/limits'
import { readinessOf, type ViewState } from '@/ui/StateView'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import type { Uuid } from '@/lib/contract/types'
import { categoryOptionsOf, type CategoryOption } from '@/features/categories/catalogue'
import type { TransactionRowView } from '@/features/transactions/data/mappers'
import { useTransactionSheetActions } from '@/features/transactions/state/sheet'
import { useRecurringHistorySheetActions } from '@/features/recurring/state/historySheet'
import { useMerchantAssignment } from '@/features/categories/hooks/useMerchantAssignment'
import { payeeViewOf, type PayeeView } from '../data/payee'
import { usePayeeSheetActions, usePayeeSheetState, type PayeePanel } from '../state/sheet'

const SAME_PAYEE_STANDS_IN = { standsInWhileUnchanged: ['payee'] } as const

export function usePayeeViewModel(payeeKey: string) {
  const now = useNow()
  const today = localDayIso(now)
  const filter = useMemo(() => ({ payee: payeeKey }), [payeeKey])
  const feed = useNabuPages('transactions', { filter, take: FEED_PAGE_SIZE }, SAME_PAYEE_STANDS_IN)
  const totals = useNabuQuery('monthTotals', { filter })
  const summary = useNabuQuery('payeeSummary', { payeeKey })
  const profile = useNabuQuery('payeeProfile', { payeeKey })
  const series = useNabuEveryPage('payeeSeries', { payeeKey })
  const categories = useNabuEveryPage('categories', undefined)
  const setWebsite = useNabuMutation('setMerchantWebsite')
  const notSamePayee = useNabuMutation('notSamePayee')
  const markMove = useNabuMutation('markMove')
  const { assignMerchant } = useMerchantAssignment()
  const transaction = useTransactionSheetActions()
  const history = useRecurringHistorySheetActions()
  const navigate = useNavigate()
  const sheet = usePayeeSheetState()
  const actions = usePayeeSheetActions()

  const view = useMemo<ViewState<PayeeView>>(() => {
    const summaryView = viewOf(summary, (flow) => ({ flow }))
    if (summaryView.state !== 'ready') return summaryView
    const profileView = viewOf(profile, (known) => ({ known }))
    if (profileView.state !== 'ready') return profileView
    const payeeView = viewOf(feed.items, (events) => payeeViewOf({ payeeKey, events, summary: summaryView.flow, profile: profileView.known, series: series.data ?? [], today, totals: totals.data ?? null }))
    return payeeView.state === 'ready' ? { ...payeeView, ...readinessOf([payeeView, summaryView, profileView]) } : payeeView
  }, [summary, profile, feed.items, payeeKey, series.data, today, totals.data])
  const payee = view.state === 'ready' ? view : null

  const categoryOptions = useMemo(() => categoryOptionsOf(categories.data ?? [], payee?.categoryId ?? null), [categories.data, payee?.categoryId])

  const { runSaying, submitSaying } = actions

  const togglePanel = useCallback((panel: PayeePanel) => actions.togglePanel(panel, payee?.website ?? ''), [actions, payee?.website])

  const name = payee?.name ?? ''
  const newest = payee?.newest ?? null

  return {
    view,
    hasMore: feed.hasMore,
    loadingMore: feed.loadingMore,
    loadMore: feed.loadMore,
    busy: sheet.busy,
    stalled: sheet.stalled,
    failure: sheet.failure,
    panel: sheet.panel,
    togglePanel,
    categoryOptions,
    website: sheet.website,
    editWebsite: actions.editWebsite,
    openTransaction: useCallback((row: TransactionRowView) => transaction.open(row.id), [transaction]),
    openSeries: useCallback((seriesId: Uuid) => history.open(seriesId), [history]),
    assignCategory: useCallback(
      (category: CategoryOption) => runSaying(() => assignMerchant(payeeKey, category), `Every ${name} payment is now ${category.name}`),
      [runSaying, assignMerchant, payeeKey, name],
    ),
    saveWebsite: useCallback(() => {
      const domain = sheet.website.trim() || null
      return submitSaying(() => setWebsite.mutateAsync({ merchantKey: payeeKey, domain }), domain ? `Looking up the logo for ${name}` : `Website cleared for ${name}`)
    }, [submitSaying, setWebsite, payeeKey, sheet.website, name]),
    keepApart: useCallback((alias: { payeeKey: string; name: string }) => runSaying(() => notSamePayee.mutateAsync({ payeeKey: alias.payeeKey }), `${alias.name} is a separate payee again`), [runSaying, notSamePayee]),
    markOwnAccount: useCallback(
      () => newest && runSaying(() => markMove.mutateAsync({ recordId: newest.faceRecordId, accountId: null, alwaysForPayee: true }), `Every ${name} line is now a move between your accounts`),
      [newest, runSaying, markMove, name],
    ),
    samePayeeAs: useCallback(() => {
      if (!newest) return
      transaction.startPicking('samePayee', newest)
      void navigate({ to: '/transactions' })
    }, [newest, transaction, navigate]),
  }
}
