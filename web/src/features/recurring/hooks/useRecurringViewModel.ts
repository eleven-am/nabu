import { useCallback, useMemo } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import { announceOutcome } from '@/lib/announce/outcome'
import { replacingSearch } from '@/lib/routing/search'
import { readinessOf } from '@/ui/StateView'
import type { Uuid } from '@/lib/contract/types'
import { noLongerRecurring, recurringAgain, recurringPageOf, type RecurringFilter } from '../data/mappers'
import { useRecurringHistorySheetActions } from '../state/historySheet'

const route = getRouteApi('/_app/recurring')

type RecurringSearch = ReturnType<typeof route.useSearch>

export function useRecurringViewModel() {
  const search = route.useSearch()
  const q = search.q ?? ''
  const show: RecurringFilter = search.show ?? 'all'
  const navigate = route.useNavigate()
  const now = useNow()
  const today = localDayIso(now)
  const recurring = useNabuQuery('recurringView', { show, search: q })
  const entries = useNabuPages('recurringEntries', { show, search: q })
  const dismiss = useNabuMutation('dismissRecurring')
  const restore = useNabuMutation('restoreRecurring')
  const history = useRecurringHistorySheetActions()

  const view = useMemo(() => {
    const entriesView = viewOf(entries.items, () => ({}))
    if (entriesView.state === 'loading' || entriesView.state === 'error' || entriesView.state === 'unauthorized') return entriesView
    const page = viewOf(recurring, (data) => recurringPageOf(data, entries.items.data ?? [], today))
    return page.state === 'ready' ? { ...page, ...readinessOf([page, entriesView]) } : page
  }, [recurring, entries.items, today])

  const setQuery = useCallback((value: string) => void navigate(replacingSearch<RecurringSearch>((previous) => ({ ...previous, q: value === '' ? undefined : value }))), [navigate])

  const setShow = useCallback((value: RecurringFilter) => void navigate(replacingSearch<RecurringSearch>((previous) => ({ ...previous, show: value === 'all' ? undefined : value }))), [navigate])

  const notRecurring = useCallback((id: Uuid, name: string) => announceOutcome(() => dismiss.mutateAsync({ seriesId: id }), noLongerRecurring(name)), [dismiss])

  const bringBack = useCallback((id: Uuid, name: string) => announceOutcome(() => restore.mutateAsync({ seriesId: id }), recurringAgain(name)), [restore])

  return { view, hasMore: entries.hasMore, loadingMore: entries.loadingMore, loadMore: entries.loadMore, query: q, setQuery, show, setShow, notRecurring, bringBack, showHistory: history.open, busy: dismiss.isPending || restore.isPending }
}
