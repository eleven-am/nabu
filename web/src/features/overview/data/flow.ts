import type { BucketField, IsoDate, TransactionGroup } from '@/lib/contract/types'
import { formatDay, formatMonth, localDayIso } from '@/lib/dates/format'
import { addMonths, monthIndex, monthOf, type CalendarMonth } from '@/lib/dates/months'
import { flowColumnOf } from '@/lib/charts/flowColumns'
import { readinessOf, type ViewState } from '@/ui/StateView'
import type { FlowColumn } from '@/ui/FlowBars'
import { zeroAmount } from './amounts'

const DAY = 86_400_000

export type Frame = 'month' | 'year' | 'all'

export const frames: { value: Frame; label: string }[] = [
  { value: 'month', label: 'Month' },
  { value: 'year', label: 'Year' },
  { value: 'all', label: 'All time' },
]

export interface Period extends CalendarMonth {
  frame: Frame
}

export interface FlowRange {
  by: BucketField
  from: IsoDate
  to: IsoDate
  starts: IsoDate[]
}

function iso(ms: number) {
  return new Date(ms).toISOString().slice(0, 10) as IsoDate
}

function currentMonth(now: number): CalendarMonth {
  return monthOf(localDayIso(now))
}

function periodAt(frame: Frame, at: CalendarMonth): Period {
  return { frame, year: at.year, month: at.month }
}

function indexOf(period: Period) {
  return period.frame === 'year' ? period.year : monthIndex(period)
}

export function periodOf(frame: Frame, key: string | undefined, now: number): Period {
  const current = periodAt(frame, currentMonth(now))
  const parts = key?.match(/^(\d{4})(?:-(\d{2}))?$/)
  if (!parts) return current
  const year = Number(parts[1])
  const month = parts[2] ? Number(parts[2]) : 12
  if (month < 1 || month > 12) return current
  const requested = inFrame(periodAt('month', { year, month }), frame, now)
  return indexOf(requested) > indexOf(current) ? current : requested
}

export function periodKey(period: Period) {
  return period.frame === 'year' ? String(period.year) : `${period.year}-${String(period.month).padStart(2, '0')}`
}

export function stepPeriod(period: Period, delta: number): Period {
  if (period.frame === 'all') return period
  if (period.frame === 'year') return { ...period, year: period.year + delta }
  return { ...period, ...addMonths(period, delta) }
}

export function inFrame(period: Period, frame: Frame, now: number): Period {
  if (frame === period.frame) return period
  if (frame === 'all') return periodAt('all', currentMonth(now))
  if (frame === 'year') return periodAt('year', period)
  const current = currentMonth(now)
  return periodAt('month', { year: period.year, month: period.year === current.year ? current.month : 12 })
}

export function isLatest(period: Period, now: number) {
  return indexOf(period) >= indexOf(periodAt(period.frame, currentMonth(now)))
}

export function isEarliest(period: Period, earliest: CalendarMonth | null) {
  return period.frame === 'all' || earliest === null || indexOf(period) <= indexOf(periodAt(period.frame, earliest))
}

export function periodRange(period: Period, now: number, earliest: CalendarMonth | null): FlowRange {
  const last = Date.parse(localDayIso(now))
  if (period.frame === 'all') {
    const first = earliest ?? currentMonth(now)
    return { by: 'bookingMonth', from: iso(Date.UTC(first.year, first.month - 1, 1)), to: iso(last), starts: [] }
  }
  if (period.frame === 'year') {
    const end = Math.min(Date.UTC(period.year, 11, 31), last)
    return { by: 'bookingMonth', from: iso(Date.UTC(period.year, 0, 1)), to: iso(end), starts: [] }
  }
  const end = Math.min(Date.UTC(period.year, period.month, 0), last)
  const starts: IsoDate[] = []
  for (let day = Date.UTC(period.year, period.month - 1, 1); day <= end; day += DAY) starts.push(iso(day))
  return { by: 'bookingDate', from: starts[0] ?? iso(end), to: iso(end), starts }
}

export function rangeOf(frame: Frame, now: number): FlowRange {
  return periodRange(periodOf(frame, undefined, now), now, null)
}

export function captionOf(period: Period, now: number) {
  if (period.frame === 'all') return 'All time'
  const latest = isLatest(period, now)
  if (period.frame === 'year') return latest ? `${period.year} so far` : String(period.year)
  const name = formatMonth(period.year, period.month)
  return latest ? `${name} so far` : `${name} ${period.year}`
}

export function toFlowView(totals: TransactionGroup[], currency: string) {
  return {
    currency,
    received: totals.find((group) => group.key.direction === 'credit')?.sum.amount ?? zeroAmount,
    spent: totals.find((group) => group.key.direction === 'debit')?.sum.amount ?? zeroAmount,
  }
}

export type FlowView = ReturnType<typeof toFlowView>

export function dayColumns(range: FlowRange, groups: TransactionGroup[], currency: string): FlowColumn[] {
  const amountAt = (bucket: IsoDate, direction: 'credit' | 'debit') => groups.find((group) => group.key.bucket === bucket && group.key.direction === direction)?.sum.amount ?? zeroAmount
  return range.starts.map((start) =>
    flowColumnOf({ key: start, label: String(Number(start.slice(8, 10))), title: formatDay(start, true), amounts: { received: amountAt(start, 'credit'), spent: amountAt(start, 'debit') }, currency, active: false }),
  )
}

type Unready = Exclude<ViewState<object>, { state: 'ready' }>

function failureOf(view: ViewState<object>): Unready | null {
  return view.state === 'error' || view.state === 'unauthorized' ? view : null
}

function unreadyOf(view: ViewState<object>): Unready | null {
  return view.state === 'ready' ? null : view
}

export function readyWhenAll<T extends object>(views: ViewState<object>[], build: () => T): ViewState<T> {
  const blocked = views.map(failureOf).find((view) => view !== null) ?? views.map(unreadyOf).find((view) => view !== null)
  return blocked ?? { state: 'ready', ...build(), ...readinessOf(views) }
}
