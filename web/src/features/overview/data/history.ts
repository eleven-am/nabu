import type { CategoryTotal, DecimalString, MonthlyTotals } from '@/lib/contract/types'
import { monthAtIndex, monthIndex, monthsBetween, type CalendarMonth } from '@/lib/dates/months'
import { barHeightOf, monthColumnOf } from '@/lib/charts/flowColumns'
import type { FlowColumn } from '@/ui/FlowBars'
import { labelOf } from '@/features/categories/catalogue'
import type { Period } from './flow'
import { zeroAmount } from './amounts'

export const HISTORY_MONTHS = 24

const uncategorisedKey = 'none'

export interface CategoryLine {
  key: string
  name: string
  color: string
  total: DecimalString
  weight: number
}

function totalOf(month: MonthlyTotals | undefined, currency: string, direction: 'credit' | 'debit') {
  return month?.entries.find((entry) => entry.currency === currency && entry.direction === direction)?.total ?? zeroAmount
}

function monthsFrom(first: CalendarMonth | null, last: CalendarMonth | null): CalendarMonth[] {
  return first === null || last === null ? [] : monthsBetween(first, last)
}

function columnMonths(history: MonthlyTotals[], period: Period, start: CalendarMonth | null): CalendarMonth[] {
  if (period.frame === 'all') return monthsFrom(start && laterOf(start, oldestMonth(history)), latestMonth(history))
  return monthsFrom({ year: period.year, month: 1 }, latestMonth(history.filter((month) => month.year === period.year)))
}

function laterOf(start: CalendarMonth, oldest: CalendarMonth | null) {
  return oldest !== null && monthIndex(oldest) > monthIndex(start) ? oldest : start
}

function extremeMonth(history: MonthlyTotals[], pick: (...indexes: number[]) => number): CalendarMonth | null {
  return history.length === 0 ? null : monthAtIndex(pick(...history.map(monthIndex)))
}

function oldestMonth(history: MonthlyTotals[]): CalendarMonth | null {
  return extremeMonth(history, Math.min)
}

function latestMonth(history: MonthlyTotals[]): CalendarMonth | null {
  return extremeMonth(history, Math.max)
}

export function monthColumns(history: MonthlyTotals[], period: Period, currency: string, start: CalendarMonth | null): FlowColumn[] {
  return columnMonths(history, period, start).map((at) => {
    const month = history.find((candidate) => candidate.year === at.year && candidate.month === at.month)
    return monthColumnOf(at, { received: totalOf(month, currency, 'credit'), spent: totalOf(month, currency, 'debit') }, currency)
  })
}

export function categoryLines(totals: CategoryTotal[]): CategoryLine[] {
  const peak = Math.max(1, ...totals.map((line) => barHeightOf(line.total)))
  return totals.map((line) => {
    const label = labelOf(line.category)
    return { key: line.category?.id ?? uncategorisedKey, name: label.name, color: label.color, total: line.total, weight: barHeightOf(line.total) / peak }
  })
}

export function allTimeCaption(history: MonthlyTotals[], start: CalendarMonth | null): string {
  const oldest = oldestMonth(history)
  return start !== null && oldest !== null && monthIndex(start) < monthIndex(oldest) ? `All time · chart shows the last ${HISTORY_MONTHS} months` : 'All time'
}

export function earliestMonth(history: MonthlyTotals[]): CalendarMonth | null {
  return oldestMonth(history.filter((month) => month.entries.length > 0))
}
