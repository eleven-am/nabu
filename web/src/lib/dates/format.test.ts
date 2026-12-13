import { describe, expect, it } from 'vitest'
import type { IsoDate, IsoDateTime } from '@/lib/contract/types'
import { daysBetween, formatDate, formatDateTime, formatDateTimeSpan, formatDay, formatElapsed, formatLocalDay, formatRelativeDay, formatTime, localDayIso } from './format'

const date = (value: string) => value as IsoDate
const localNow = (hour: number) => new Date(2026, 11, 5, hour, 30).getTime()

describe('localDayIso', () => {
  it.each([0, 3, 12, 23])('is the local calendar day at %i:30, never the UTC one', (hour) => {
    expect(localDayIso(localNow(hour))).toBe('2026-12-05')
  })
})

describe('formatRelativeDay', () => {
  it('calls a date due today "today"', () => {
    expect(formatRelativeDay(date('2026-12-05'), date('2026-12-05'))).toBe('today')
  })

  it('counts calendar days from today', () => {
    expect(formatRelativeDay(date('2026-12-06'), date('2026-12-05'))).toBe('tomorrow')
    expect(formatRelativeDay(date('2026-12-09'), date('2026-12-05'))).toBe('in 4 days')
    expect(formatRelativeDay(date('2026-12-04'), date('2026-12-05'))).toBe('yesterday')
  })

  it('moves to months for dates far away', () => {
    expect(formatRelativeDay(date('2027-03-05'), date('2026-12-05'))).toBe('in 3 months')
  })
})

describe('formatDate', () => {
  it('leaves the year out in the current year and shows it otherwise', () => {
    expect(formatDate(date('2026-03-01'), date('2026-12-05'))).toBe(formatDay(date('2026-03-01')))
    expect(formatDate(date('2025-12-24'), date('2026-12-05'))).toBe(formatDay(date('2025-12-24'), true))
  })
})

describe('daysBetween', () => {
  it('counts calendar days between two dates, negative when the second is earlier', () => {
    expect(daysBetween(date('2026-12-03'), date('2026-12-08'))).toBe(5)
    expect(daysBetween(date('2026-03-01'), date('2026-04-01'))).toBe(31)
    expect(daysBetween(date('2026-12-08'), date('2026-12-03'))).toBe(-5)
  })
})

describe('formatDateTimeSpan', () => {
  const local = (day: number, hour: number) => new Date(2026, 11, day, hour, 0).toISOString() as IsoDateTime

  it('names the day once and the two times when the span stays within one local day', () => {
    expect(formatDateTimeSpan(local(11, 8), local(11, 14))).toBe(`${formatLocalDay(local(11, 8))}, ${formatTime(local(11, 8))}–${formatTime(local(11, 14))}`)
  })

  it('names both moments when the span crosses midnight', () => {
    expect(formatDateTimeSpan(local(10, 22), local(11, 6))).toBe(`${formatDateTime(local(10, 22))} – ${formatDateTime(local(11, 6))}`)
  })
})

describe('formatElapsed', () => {
  const now = Date.parse('2026-12-09T11:00:00Z')

  it('reads a timestamp a few seconds ahead of the clock as just now', () => {
    expect(formatElapsed('2026-12-09T11:00:10Z', now)).toBe('just now')
  })

  it('leaves past times as relative phrases', () => {
    expect(formatElapsed('2026-12-09T08:00:00Z', now)).toBe('3 hours ago')
  })

  it('leaves genuinely future times as relative phrases', () => {
    expect(formatElapsed('2026-12-09T11:05:00Z', now)).toBe('in 5 minutes')
  })
})
