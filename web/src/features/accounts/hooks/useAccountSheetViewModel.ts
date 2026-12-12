import { useCallback, useMemo } from 'react'
import { useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { FEED_PAGE_SIZE } from '@/lib/data/limits'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import type { Uuid } from '@/lib/contract/types'
import { useDismissWhenGone } from '@/ui/hooks/useDismissWhenGone'
import { accountStatementUrl } from '@/lib/download/documentLinks'
import { toTrendLine } from '@/features/overview/data/trend'
import { groupByMonth, type TransactionRowView } from '@/features/transactions/data/mappers'
import { useTransactionSheetActions } from '@/features/transactions/state/sheet'
import { useBankReconnect } from '@/features/banks/hooks/useBankReconnect'
import { accountChartsOf, balanceSpans, heldAccountOf, moneyInAndOutOf, movedBetweenAccountsOf, spanRangeOf } from '../data/sheet'
import { useAccountSheetActions, useAccountSheetState } from '../state/sheet'

export function useAccountSheetViewModel(accountId: Uuid) {
  const now = useNow()
  const today = localDayIso(now)
  const span = useAccountSheetState((state) => state.span)
  const chosen = useAccountSheetState((state) => state.chart)
  const sheet = useAccountSheetActions()
  const transaction = useTransactionSheetActions()
  const { reconnectTo, reconnecting } = useBankReconnect()
  const read = useNabuQuery('heldAccount', { accountId })
  const start = useNabuQuery('activityStart', undefined, span === 'all')

  const held = useMemo(() => (read.data ? heldAccountOf(read.data) : null), [read.data])
  useDismissWhenGone(read.isSuccess && !read.isPlaceholderData && held === null, sheet.close)

  const currency = held?.account.currency ?? ''
  const balanceReported = held?.account.balanceReported ?? false
  const range = useMemo(() => spanRangeOf(span, today, start.data ?? null), [span, today, start.data])
  const trend = useNabuQuery('balanceTrend', { from: range.from, to: range.to, step: range.step, account: accountId }, balanceReported)
  const groups = useNabuQuery('transactionGroups', { by: 'bookingMonth', currency, from: range.from, to: range.to, account: accountId }, held !== null)
  const filter = useMemo(() => ({ accountID: accountId }), [accountId])
  const feed = useNabuPages('transactions', { filter, take: FEED_PAGE_SIZE })
  const totals = useNabuQuery('monthTotals', { filter })

  const balance = useMemo(() => viewOf(trend, (data) => toTrendLine(data, currency, range.step)), [trend, currency, range.step])
  const flows = useMemo(() => viewOf(groups, (data) => moneyInAndOutOf(range.months, data, currency)), [groups, range.months, currency])
  const transfers = useMemo(() => viewOf(groups, (data) => movedBetweenAccountsOf(range.months, data, currency)), [groups, range.months, currency])
  const charts = useMemo(() => accountChartsOf(chosen, { balance: balanceReported, transfers: transfers.state === 'ready' }), [chosen, balanceReported, transfers.state])
  const months = useMemo(
    () =>
      viewOf(feed.items, (rows) => {
        const grouped = groupByMonth({ events: rows, today, totals: totals.data ?? null })
        return grouped.length === 0 ? null : { months: grouped }
      }),
    [feed.items, today, totals.data],
  )

  const bank = held?.bank ?? null
  const statementUrl = useMemo(() => accountStatementUrl(accountId, { from: range.from, to: range.to }), [accountId, range.from, range.to])

  return {
    held,
    attention: bank !== null && (bank.access.ending || bank.access.ended),
    reconnect: useCallback(() => (bank ? reconnectTo(bank) : undefined), [bank, reconnectTo]),
    reconnecting,
    spans: balanceSpans,
    span,
    showSpan: sheet.showSpan,
    charts: charts.options,
    chart: charts.shown,
    showChart: sheet.showChart,
    statementUrl,
    balance,
    flows,
    transfers,
    months,
    hasMore: feed.hasMore,
    loadingMore: feed.loadingMore,
    loadMore: feed.loadMore,
    openTransaction: useCallback((row: TransactionRowView) => transaction.open(row.id), [transaction]),
  }
}
