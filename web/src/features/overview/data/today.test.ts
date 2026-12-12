import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { IsoDate } from '@/lib/contract/types'
import { localDayIso } from '@/lib/dates/format'
import { recurringPageOf } from '@/features/recurring/data/mappers'
import { captionOf, periodKey, periodOf, rangeOf } from './flow'

const zone = process.env.TZ

beforeAll(() => {
  process.env.TZ = 'Pacific/Kiritimati'
})

afterAll(() => {
  process.env.TZ = zone
})

function recurringMonthFor(today: IsoDate) {
  const page = recurringPageOf({ month: `${today.slice(0, 7)}-01` as IsoDate, groups: ['to_pay'], hidden: 0, summary: [], searching: false, matched: 0, following: 0, empty: false }, [], today)
  return page?.groups[0]?.title.replace('Still to pay in ', '')
}

describe('today on the overview', () => {
  const now = Date.UTC(2026, 11, 31, 20)

  it('is the same local day the recurring page asks the server for, even when UTC is still on the day before', () => {
    const today = localDayIso(now)

    expect(today).toBe('2027-01-01')
    expect(periodKey(periodOf('month', undefined, now))).toBe('2027-01')
    expect(rangeOf('month', now).to).toBe(today)
    expect(captionOf(periodOf('month', undefined, now), now)).toBe(`${recurringMonthFor(today)} so far`)
  })
})
