import { useCallback, useMemo, useState } from 'react'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { failureOf } from '@/lib/data/operations'
import { failureText } from '@/lib/announce/failureText'
import { announceOutcome } from '@/lib/announce/outcome'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import { tabDocumentUrl } from '@/lib/download/documentLinks'
import type { Uuid } from '@/lib/contract/types'
import { groupByMonth, type TransactionRowView } from '@/features/transactions/data/mappers'
import { useTransactionSheetActions } from '@/features/transactions/state/sheet'
import { tabDetailOf } from '../data/mappers'
import { useAddToTabActions } from '../state/addSheet'

const route = getRouteApi('/_app/tabs/$tabId')

export interface TabDraft {
  name: string
  note: string
}

const couldNotSave = 'The tab could not be saved. Try again.'

export function useTabViewModel() {
  const tabId = route.useParams().tabId as Uuid
  const today = localDayIso(useNow())
  const navigate = useNavigate()
  const tab = useNabuQuery('tab', { id: tabId })
  const feed = useNabuPages('tabTransactions', { tabId })
  const update = useNabuMutation('updateTab')
  const remove = useNabuMutation('deleteTab')
  const transaction = useTransactionSheetActions()
  const adding = useAddToTabActions()
  const [draft, setDraft] = useState<TabDraft | null>(null)
  const [failure, setFailure] = useState<string | null>(null)

  const detail = useMemo(() => viewOf(tab, (found) => (found ? { tab: tabDetailOf(found) } : null)), [tab])
  const months = useMemo(
    () =>
      viewOf(feed.items, (rows) => {
        const grouped = groupByMonth({ events: rows, today, totals: null })
        return grouped.length === 0 ? null : { months: grouped }
      }),
    [feed.items, today],
  )
  const documentUrl = useMemo(() => tabDocumentUrl(tabId), [tabId])
  const current = detail.state === 'ready' ? detail.tab : null

  const startEditing = useCallback(() => {
    if (current === null) return
    setDraft({ name: current.name, note: current.note ?? '' })
    setFailure(null)
  }, [current])

  const editDraft = useCallback((change: Partial<TabDraft>) => setDraft((previous) => (previous === null ? previous : { ...previous, ...change })), [])

  const cancelEditing = useCallback(() => {
    setDraft(null)
    setFailure(null)
  }, [])

  const saveDraft = useCallback(async () => {
    if (draft === null) return
    try {
      await update.mutateAsync({ id: tabId, name: draft.name.trim(), note: draft.note.trim() === '' ? null : draft.note.trim() })
      setDraft(null)
    } catch (error) {
      setFailure(failureText(failureOf(error), couldNotSave))
    }
  }, [draft, update, tabId])

  const deleteTab = useCallback(async () => {
    const name = current?.name ?? 'The tab'
    const deleted = await announceOutcome(() => remove.mutateAsync({ id: tabId }), { success: `${name} was deleted`, failure: `${name} could not be deleted. Try again.` })
    if (deleted) await navigate({ to: '/tabs' })
  }, [current, remove, tabId, navigate])

  return {
    detail,
    months,
    hasMore: feed.hasMore,
    loadingMore: feed.loadingMore,
    loadMore: feed.loadMore,
    documentUrl,
    draft,
    failure,
    saving: update.isPending,
    deleting: remove.isPending,
    startEditing,
    editDraft,
    cancelEditing,
    saveDraft,
    deleteTab,
    addTransactions: useCallback(() => adding.open(tabId), [adding, tabId]),
    openTransaction: useCallback((row: TransactionRowView) => transaction.open(row.id), [transaction]),
  }
}
