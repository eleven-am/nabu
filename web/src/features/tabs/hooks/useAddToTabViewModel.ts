import { useCallback, useMemo } from 'react'
import { useNabuMutation, useNabuPages, useNabuQuery, viewOf } from '@/lib/data/hooks'
import { announceSuccess } from '@/lib/announce/outcome'
import { useNow } from '@/lib/clock/clock'
import { localDayIso } from '@/lib/dates/format'
import type { IsoDate, Uuid } from '@/lib/contract/types'
import { countText, suggestionOf, suggestionPeriodOf } from '../data/mappers'
import { useAddToTabActions, useAddToTabState } from '../state/addSheet'

const noTab = '' as Uuid

export function useAddToTabViewModel() {
  const sheet = useAddToTabState()
  const actions = useAddToTabActions()
  const today = localDayIso(useNow())
  const tabId = sheet.tabId ?? noTab
  const shown = sheet.tabId !== null
  const tab = useNabuQuery('tab', { id: tabId }, shown)
  const found = tab.data ?? null
  const period = useMemo(() => suggestionPeriodOf(found, { from: sheet.from ?? undefined, to: sheet.to ?? undefined }, today), [found, sheet.from, sheet.to, today])
  const suggestions = useNabuPages('tabSuggestions', { tabId, from: period.from, to: period.to }, { enabled: shown && period.from <= period.to })
  const add = useNabuMutation('addToTab')

  const picked = useMemo(() => new Set(sheet.picked), [sheet.picked])
  const rows = useMemo(() => viewOf(suggestions.items, (events) => (events.length === 0 ? null : { rows: events.map((event) => suggestionOf(event, picked)), listed: events.length })), [suggestions.items, picked])
  const listed = rows.state === 'ready' ? rows.listed : 0
  const name = found?.name ?? 'the tab'

  const confirm = useCallback(() => {
    const eventIds = sheet.picked
    if (eventIds.length === 0) return
    return actions.run(async () => {
      await add.mutateAsync({ tabId, eventIds })
      return () => {
        actions.close()
        announceSuccess(`Added ${countText(eventIds.length)} to ${name}`)
      }
    })
  }, [sheet.picked, actions, add, tabId, name])

  return {
    open: shown,
    title: found ? `Add to ${found.name}` : 'Add transactions',
    period,
    rows,
    pickedCount: sheet.picked.length,
    selection: `${sheet.picked.length} of ${listed} selected`,
    busy: sheet.busy,
    hasMore: suggestions.hasMore,
    loadingMore: suggestions.loadingMore,
    loadMore: suggestions.loadMore,
    setFrom: useCallback(
      (from: string) => {
        if (from !== '') actions.choosePeriod({ from: from as IsoDate })
      },
      [actions],
    ),
    setTo: useCallback(
      (to: string) => {
        if (to !== '') actions.choosePeriod({ to: to as IsoDate })
      },
      [actions],
    ),
    toggle: actions.toggle,
    confirm,
    close: actions.close,
  }
}
