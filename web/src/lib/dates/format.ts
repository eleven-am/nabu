import type { IsoDate, IsoDateTime } from '@/lib/contract/types'

const dayFormat = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', timeZone: 'UTC' })
const dayYearFormat = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
const monthFormat = new Intl.DateTimeFormat(undefined, { month: 'long', timeZone: 'UTC' })
const monthShortFormat = new Intl.DateTimeFormat(undefined, { month: 'short', timeZone: 'UTC' })
const weekdayFormat = new Intl.DateTimeFormat(undefined, { weekday: 'long', timeZone: 'UTC' })
const timeFormat = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' })
const dateTimeFormat = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
const relative = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })

export function formatDay(date: IsoDate, withYear = false) {
  return (withYear ? dayYearFormat : dayFormat).format(Date.parse(date))
}

export function formatDate(date: IsoDate, today: IsoDate) {
  return formatDay(date, date.slice(0, 4) !== today.slice(0, 4))
}

export function formatWeekday(date: IsoDate) {
  return weekdayFormat.format(Date.parse(date))
}

export function formatMonth(year: number, month: number, short = false) {
  return (short ? monthShortFormat : monthFormat).format(Date.UTC(year, month - 1, 1))
}

export function formatLocalDay(at: IsoDateTime, withYear = false) {
  return new Date(at).toLocaleDateString(undefined, withYear ? { day: 'numeric', month: 'short', year: 'numeric' } : { day: 'numeric', month: 'short' })
}

export function formatTime(at: IsoDateTime) {
  return timeFormat.format(Date.parse(at))
}

export function formatDateTime(at: IsoDateTime) {
  return dateTimeFormat.format(Date.parse(at))
}

export function formatDateTimeSpan(from: IsoDateTime, to: IsoDateTime) {
  if (new Date(from).toDateString() === new Date(to).toDateString()) return `${formatLocalDay(from)}, ${formatTime(from)}–${formatTime(to)}`
  return `${formatDateTime(from)} – ${formatDateTime(to)}`
}

export function formatRelative(at: string, now: number) {
  const diff = Date.parse(at) - now
  const abs = Math.abs(diff)
  if (abs < 60_000) return relative.format(Math.round(diff / 1000), 'second')
  if (abs < 3_600_000) return relative.format(Math.round(diff / 60_000), 'minute')
  if (abs < 86_400_000) return relative.format(Math.round(diff / 3_600_000), 'hour')
  if (abs < 45 * 86_400_000) return relative.format(Math.round(diff / 86_400_000), 'day')
  return relative.format(Math.round(diff / (30 * 86_400_000)), 'month')
}

const clockSkewToleranceMs = 60_000

export function formatElapsed(at: string, now: number) {
  const ahead = Date.parse(at) - now
  if (ahead > 0 && ahead < clockSkewToleranceMs) return 'just now'
  return formatRelative(at, now)
}

export function formatRelativeDay(date: IsoDate, today: IsoDate) {
  const days = daysBetween(today, date)
  if (Math.abs(days) < 45) return relative.format(days, 'day')
  return relative.format(Math.round(days / 30), 'month')
}

export function formatCountdown(remainingMs: number) {
  const total = Math.max(0, Math.floor(remainingMs / 1000))
  const days = Math.floor(total / 86_400)
  const hours = Math.floor((total % 86_400) / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${String(minutes).padStart(2, '0')}m`
  return `${minutes}:${String(seconds).padStart(2, '0')}`
}

const millisecondsPerDay = 86_400_000

export function daysBetween(from: IsoDate, to: IsoDate) {
  return Math.round((Date.parse(to) - Date.parse(from)) / millisecondsPerDay)
}

export function localDayIso(now: number): IsoDate {
  const date = new Date(now)
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${date.getFullYear()}-${month}-${day}` as IsoDate
}

