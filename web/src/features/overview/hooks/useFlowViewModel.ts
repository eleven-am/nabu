import { useCallback, useMemo } from 'react'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useNabuQuery, viewOf } from '@/lib/data/hooks'
import { useNow } from '@/lib/clock/clock'
import { replacingSearch } from '@/lib/routing/search'
import { readinessOf, type ViewState } from '@/ui/StateView'
import type { IsoDate } from '@/lib/contract/types'
import { captionOf, dayColumns, frames, inFrame, isEarliest, isLatest, periodKey, periodOf, periodRange, readyWhenAll, stepPeriod, toFlowView, type Frame } from '../data/flow'
import { monthOf } from '@/lib/dates/months'
import { allTimeCaption, categoryLines, earliestMonth, monthColumns } from '../data/history'
import type { HoldingSelection } from '../data/mappers'
import { charts, type ChartKind } from '../data/trend'
import { useBalanceTrendViewModel } from './useBalanceTrendViewModel'
import { useMonthlyHistory } from './useMonthlyHistory'

const route = getRouteApi('/_app/')

type OverviewSearch = ReturnType<typeof route.useSearch>
const ready: ViewState<object> = { state: 'ready' }

export function useFlowViewModel(selection: HoldingSelection) {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const now = useNow()
  const currencies = selection.currencies
  const currency = selection.active.currency
  const frame = search.frame ?? 'month'
  const chart = search.chart ?? 'spending'
  const period = useMemo(() => periodOf(frame, search.period, now), [frame, search.period, now])
  const { history, view: historyView } = useMonthlyHistory()
  const activity = useNabuQuery('activityStart', undefined)
  const start = useMemo(() => (activity.data ? monthOf(activity.data) : null), [activity.data])
  const startKnown = frame !== 'all' || activity.isSuccess
  const earliest = useMemo(() => earliestMonth(history ?? []), [history])
  const range = useMemo(() => periodRange(period, now, start), [period, now, start])
  const curve = frame === 'month'
  const groups = useNabuQuery('transactionGroups', { by: range.by, currency, from: range.from, to: range.to }, curve)
  const totals = useNabuQuery('transactionGroups', { by: null, currency, from: range.from, to: range.to }, startKnown)
  const categoryTotals = useNabuQuery('categoryTotals', { currency, from: range.from, to: range.to }, startKnown)
  const trend = useBalanceTrendViewModel(currency, frame, range, chart === 'balance' && startKnown)

  const groupsView = useMemo(() => (curve ? viewOf(groups, () => ({})) : ready), [curve, groups])
  const totalsView = useMemo(() => viewOf(totals, () => ({})), [totals])
  const startView = useMemo(() => (frame === 'all' ? viewOf(activity, () => ({})) : ready), [frame, activity])
  const categoryTotalsView = useMemo(() => viewOf(categoryTotals, () => ({})), [categoryTotals])
  const view = useMemo(
    () =>
      readyWhenAll([startView, categoryTotalsView, groupsView, totalsView, historyView], () => {
        return {
          flow: toFlowView(totals.data ?? [], currency),
          bars: curve ? dayColumns(range, groups.data ?? [], currency) : monthColumns(history ?? [], period, currency, start),
          categories: categoryLines(categoryTotals.data?.categories ?? []),
          coverage: categoryTotals.data?.coverage ?? null,
        }
      }),
    [startView, categoryTotalsView, groupsView, totalsView, historyView, range, groups.data, totals.data, categoryTotals.data, history, curve, period, currency, start],
  )

  const updating = useMemo(() => readinessOf(chart === 'balance' ? [view, trend] : [view]).updating === true, [chart, view, trend])

  const go = useCallback((nextFrame: Frame, next: string) => void navigate(replacingSearch<OverviewSearch>((previous) => ({ ...previous, frame: nextFrame, period: next }))), [navigate])
  const setFrame = useCallback((value: Frame) => go(value, periodKey(inFrame(period, value, now))), [go, period, now])
  const step = useCallback((delta: number) => go(period.frame, periodKey(stepPeriod(period, delta))), [go, period])
  const previous = useCallback(() => step(-1), [step])
  const next = useCallback(() => step(1), [step])
  const openMonth = useCallback((key: string) => go('month', key), [go])
  const toPage = useNavigate()
  const openDay = useCallback((day: string) => void toPage({ to: '/transactions', search: { from: day as IsoDate, to: day as IsoDate } }), [toPage])
  const openBar = frame === 'month' ? openDay : openMonth
  const setChart = useCallback((value: ChartKind) => void navigate(replacingSearch<OverviewSearch>((previous) => ({ ...previous, chart: value }))), [navigate])
  const currencyOptions = useMemo(() => currencies.map((value) => ({ value, label: value })), [currencies])
  const setCurrency = useCallback((value: string) => void navigate(replacingSearch<OverviewSearch>((previous) => ({ ...previous, currency: value }))), [navigate])

  return {
    view,
    trend,
    updating,
    frame,
    frames,
    currency,
    currencyOptions,
    caption: frame === 'all' ? allTimeCaption(history ?? [], start) : captionOf(period, now),
    span: { from: range.from, to: range.to },
    canGoBack: !isEarliest(period, earliest),
    canGoForward: !isLatest(period, now),
    previous,
    next,
    setFrame,
    setCurrency,
    openMonth,
    openBar,
    chart,
    charts,
    setChart,
  }
}
