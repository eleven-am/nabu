import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { announceSuccess } from '@/lib/announce/outcome'
import type { Uuid } from '@/lib/contract/types'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import { useDismissWhenGone } from '@/ui/hooks/useDismissWhenGone'
import { payeeSearchOf } from '@/features/transactions/data/search'
import { paymentsOf, seriesDetailOf } from '../data/mappers'
import { useRecurringHistorySheetActions, useRecurringHistorySheetState } from '../state/historySheet'

export function useRecurringHistoryViewModel() {
  const { seriesId, pendingVaries, busy, stalled } = useRecurringHistorySheetState()
  const sheet = useRecurringHistorySheetActions()
  const open = seriesId !== null
  const series = useNabuQuery('recurringSeriesById', { seriesId: seriesId ?? ('' as Uuid) }, open)
  const payments = useNabuPages('recurringPayments', { seriesId: seriesId ?? ('' as Uuid) }, { enabled: open })
  const mark = useNabuMutation('markRecurring')
  const today = localDayIso(useNow())

  const entry = series.data ?? null
  useDismissWhenGone(open && series.isSuccess && !series.isPlaceholderData && entry === null, sheet.close)
  const newestPayment = payments.items.data?.[0]?.id ?? null

  const summary = useMemo(
    () =>
      viewOf(series, () => (entry === null ? null : { series: seriesDetailOf(entry, today), transactions: payeeSearchOf(entry.payeeKey) })),
    [series, entry, today],
  )

  const history = useMemo(() => viewOf(payments.items, (rows) => (rows.length === 0 ? null : { payments: paymentsOf(rows) })), [payments.items])

  const setAmountVaries = useCallback(
    async (varies: boolean) => {
      if (entry === null || newestPayment === null) return
      sheet.holdVaries(varies)
      await sheet.run(async () => {
        const marked = await mark.mutateAsync({ eventId: newestPayment, frequency: entry.frequency, pricing: varies ? 'varying' : 'fixed' })
        return () => {
          sheet.replaceWith(marked.id)
          announceSuccess(varies ? `${entry.name} now varies in amount` : `${entry.name} now costs the same each time`)
        }
      }, `${entry.name} could not be changed. Try again.`)
    },
    [entry, newestPayment, mark, sheet],
  )

  const amountVaries = (busy ? pendingVaries : null) ?? entry?.pricing === 'varying'

  return { open, summary, history, hasMorePayments: payments.hasMore, loadingMorePayments: payments.loadingMore, loadMorePayments: payments.loadMore, amountVaries, canChangePricing: newestPayment !== null && !busy, stalled, setAmountVaries, close: sheet.close }
}
