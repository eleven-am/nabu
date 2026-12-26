import { useCallback, useEffect, useMemo, useRef } from 'react'
import { getRouteApi, useRouter, type HistoryLocation } from '@tanstack/react-router'
import { useNabuEveryPage, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import type { ViewState } from '@/ui/StateView'
import { allAccountsStatementUrl } from '@/lib/download/documentLinks'
import { FEED_PAGE_SIZE } from '@/lib/data/limits'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import { categoryOptionsOf } from '@/features/categories/catalogue'
import { groupByMonth, toAccountOptions, type MonthGroupView, type TransactionRowView } from '../data/mappers'
import { endLabelOf, filterChipsOf, filterOf, statementPeriodOf, type TransactionSearch } from '../data/search'
import { useFilterPanelActions, useFilterPanelState, useSearchTextActions, useSearchTextState } from '../state/filters'
import { useEventChooser } from './useEventChooser'

const route = getRouteApi('/_app/transactions')
const ANY_FILTER_STANDS_IN = { standsInWhileUnchanged: [] }
const SEARCH_HISTORY_IDLE_MS = 1_000

interface SearchEdit {
  typedAt: number
  entry: HistoryLocation | null
}

/** Binds transaction feed queries and filter edits to the current URL. */
export function useTransactionsViewModel() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { history } = useRouter()
  const searchEdit = useRef<SearchEdit | null>(null)
  const filter = useMemo(() => filterOf(search), [search])
  const feed = useNabuPages('transactions', { filter, take: FEED_PAGE_SIZE }, ANY_FILTER_STANDS_IN)
  const totals = useNabuQuery('monthTotals', { filter })
  const accountOptions = useNabuEveryPage('accountOptions', undefined)
  const categories = useNabuEveryPage('categories', undefined)
  const panelOpen = useFilterPanelState((state) => state.open)
  const { toggle } = useFilterPanelActions()
  const typed = useSearchTextState((state) => state.typed)
  const { type, discard } = useSearchTextActions()
  const { choose, prompt, picking } = useEventChooser()
  const today = localDayIso(useNow())

  const months = useMemo<ViewState<{ months: MonthGroupView[] }>>(
    () =>
      viewOf(feed.items, (rows) => {
        const grouped = groupByMonth({ events: rows, today, totals: totals.data ?? null })
        return grouped.length === 0 ? null : { months: grouped }
      }),
    [feed.items, today, totals.data],
  )

  const updating = months.state === 'ready' && months.updating === true
  const accounts = useMemo(() => toAccountOptions(accountOptions.data ?? []), [accountOptions.data])
  const categoryOptions = useMemo(() => categoryOptionsOf(categories.data ?? [], null), [categories.data])
  const payeeName = search.payee ? (feed.items.data?.[0]?.payeeName ?? null) : null
  const chips = useMemo(() => filterChipsOf(search, accounts, categoryOptions, payeeName), [search, accounts, categoryOptions, payeeName])

  const updateFilters = useCallback((update: (previous: TransactionSearch) => TransactionSearch) => {
    searchEdit.current = null
    return navigate({ search: update, resetScroll: false })
  }, [navigate])
  const setFilter = useCallback(
    <K extends keyof TransactionSearch>(key: K, value: TransactionSearch[K] | '') => updateFilters((previous) => ({ ...previous, [key]: value === '' ? undefined : value })),
    [updateFilters],
  )

  const writeQuery = useCallback((text: string) => {
    const edit = (searchEdit.current ??= { typedAt: performance.now(), entry: null })
    const previousEntry = history.location
    const committed = navigate({
      search: (previous) => ({ ...previous, q: text === '' ? undefined : text }),
      replace: edit.entry === previousEntry,
      resetScroll: false,
    })
    if (history.location !== previousEntry) edit.entry = history.location
    return committed
  }, [history, navigate])
  const setQuery = useCallback((text: string) => {
    const now = performance.now()
    if (searchEdit.current === null || now - searchEdit.current.typedAt >= SEARCH_HISTORY_IDLE_MS) {
      searchEdit.current = { typedAt: now, entry: null }
    } else {
      searchEdit.current.typedAt = now
    }
    type(text, writeQuery)
  }, [type, writeQuery])
  useEffect(() => {
    const unsubscribe = history.subscribe(({ action }) => {
      if (action.type === 'BACK' || action.type === 'FORWARD' || action.type === 'GO') {
        searchEdit.current = null
        discard()
      }
    })
    return () => {
      unsubscribe()
      searchEdit.current = null
      discard()
    }
  }, [discard, history])

  const removeFilter = useCallback(
    (keys: (keyof TransactionSearch)[]) => void updateFilters((previous) => ({ ...previous, ...Object.fromEntries(keys.map((key) => [key, undefined])) })),
    [updateFilters],
  )

  const clearFilters = useCallback(() => void updateFilters((previous) => ({ q: previous.q })), [updateFilters])

  const statementUrl = useMemo(() => allAccountsStatementUrl(statementPeriodOf(filter, today)), [filter, today])

  const openSheet = useCallback((row: TransactionRowView) => void choose(row), [choose])

  return {
    search,
    query: typed ?? search.q ?? '',
    updating,
    searching: typed !== null || updating,
    setQuery,
    accounts,
    categories: categoryOptions,
    months,
    filterCount: chips.length,
    chips,
    endLabel: endLabelOf(search, chips),
    panelOpen,
    togglePanel: toggle,
    hasMore: feed.hasMore,
    loadingMore: feed.loadingMore,
    loadMore: feed.loadMore,
    setFilter,
    clearFilters,
    removeFilter,
    statementUrl,
    openSheet,
    prompt,
    picking,
    reviewable: search.category === 'none',
  }
}
