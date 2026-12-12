import type { IsoDate } from '@/lib/contract/types'

export interface CalendarMonth {
  year: number
  month: number
}

export function monthKey({ year, month }: CalendarMonth) {
  return `${year}-${String(month).padStart(2, '0')}`
}

export function monthIndex({ year, month }: CalendarMonth) {
  return year * 12 + month - 1
}

export function monthAtIndex(index: number): CalendarMonth {
  return { year: Math.floor(index / 12), month: (index % 12) + 1 }
}

export function addMonths(month: CalendarMonth, delta: number): CalendarMonth {
  return monthAtIndex(monthIndex(month) + delta)
}

export function monthOf(date: IsoDate): CalendarMonth {
  return { year: Number(date.slice(0, 4)), month: Number(date.slice(5, 7)) }
}

export function firstDayOf(month: CalendarMonth): IsoDate {
  return `${monthKey(month)}-01` as IsoDate
}

export function monthsBetween(first: CalendarMonth, last: CalendarMonth): CalendarMonth[] {
  const from = monthIndex(first)
  return Array.from({ length: Math.max(0, monthIndex(last) - from + 1) }, (_, offset) => monthAtIndex(from + offset))
}
