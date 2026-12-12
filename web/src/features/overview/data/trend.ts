import type { BalanceTrend, DecimalString, IsoDate, TrendStep } from '@/lib/contract/types'
import { formatDay, formatMonth } from '@/lib/dates/format'
import { formatMoney } from '@/lib/money/format'
import type { ChartTipContent } from '@/ui/ChartTip'
import type { FlowRange, Frame } from './flow'

export interface TrendWindow {
  from: IsoDate
  to: IsoDate
  step: TrendStep
}

export interface TrendLine {
  values: DecimalString[]
  tips: ChartTipContent[]
  start: DecimalString
  end: DecimalString
}

export type ChartKind = 'spending' | 'balance'

export const charts: { value: ChartKind; label: string }[] = [
  { value: 'spending', label: 'Spending' },
  { value: 'balance', label: 'Balance' },
]

function stepOf(frame: Frame): TrendStep {
  return frame === 'month' ? 'day' : 'week'
}

export function trendWindowOf(frame: Frame, range: FlowRange): TrendWindow {
  return { from: range.from, to: range.to, step: stepOf(frame) }
}

function tipTitle(date: IsoDate, step: TrendStep) {
  if (step === 'day') return formatDay(date, true)
  if (step === 'week') return `Week of ${formatDay(date)}`
  const year = Number(date.slice(0, 4))
  return `${formatMonth(year, Number(date.slice(5, 7)))} ${year}`
}

export function toTrendLine(trends: BalanceTrend[], currency: string, step: TrendStep): TrendLine | null {
  const trend = trends.find((candidate) => candidate.currency === currency)
  const first = trend?.points[0]
  const last = trend?.points.at(-1)
  if (!trend || !first || !last || trend.points.length < 2) return null
  return {
    values: trend.points.map((point) => point.total),
    tips: trend.points.map((point) => ({ title: tipTitle(point.date, step), rows: [{ label: 'Balance', value: formatMoney(point.total, currency) }] })),
    start: first.total,
    end: last.total,
  }
}
