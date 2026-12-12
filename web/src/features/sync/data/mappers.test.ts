import { describe, expect, it } from 'vitest'
import type { HistoryRun, IsoDateTime, Uuid } from '@/lib/contract/types'
import { formatDateTimeSpan } from '@/lib/dates/format'
import { availabilityOf, lastSyncOf, recentSyncsOf, toSyncEntries } from './mappers'

const run = (overrides: Partial<HistoryRun>): HistoryRun => ({
  id: 'r1' as Uuid,
  trigger: 'manual',
  status: 'succeeded',
  requestedAt: '2026-12-09T08:00:00Z' as IsoDateTime,
  startedAt: '2026-12-09T08:00:01Z' as IsoDateTime,
  finishedAt: '2026-12-09T08:00:05Z' as IsoDateTime,
  accountsSynced: 2,
  accountsFailed: 0,
  transactionsIngested: 6,
  entriesSkipped: 0,
  errorCode: null,
  ...overrides,
})

const single = (overrides: Partial<HistoryRun>) => ({ run: run(overrides), runs: 1, from: run(overrides).requestedAt, to: run(overrides).requestedAt })

const summaryOf = (overrides: Partial<HistoryRun>) => toSyncEntries([single(overrides)]).map((view) => view.summary)

describe('sync run summary', () => {
  it('says how many bank lines could not be read when a run skipped some', () => {
    expect(summaryOf({ status: 'partial', entriesSkipped: 2, errorCode: 'entries_skipped' })).toEqual(['6 new · 2 unreadable'])
  })

  it('keeps naming other partial causes', () => {
    expect(summaryOf({ status: 'partial', accountsFailed: 1, errorCode: 'bank_access_denied' })).toEqual(['6 new · 1 account failed · bank access denied'])
  })

  it('says the daily limit was reached when a session was refused for its budget', () => {
    expect(summaryOf({ status: 'partial', errorCode: 'budget_exhausted' })).toEqual(['6 new · daily limit reached'])
  })

  it("names the bank's daily limit while a run waits for it and when it stopped the run", () => {
    expect(summaryOf({ status: 'running', errorCode: 'bank_daily_limit' })).toEqual(["waiting for the bank's daily limit"])
    expect(summaryOf({ status: 'failed', errorCode: 'bank_daily_limit' })).toEqual(["stopped by the bank's daily limit"])
  })

  it('says when a bank wanted browser details nabu could not send', () => {
    expect(summaryOf({ status: 'failed', errorCode: 'psu_headers_incomplete' })).toEqual(['the bank wanted browser details nabu could not send'])
    expect(summaryOf({ status: 'partial', accountsFailed: 1, errorCode: 'psu_headers_incomplete' })).toEqual(['6 new · 1 account failed · the bank wanted browser details nabu could not send'])
  })

  it('names failed accounts and unreadable lines when a run had both', () => {
    expect(summaryOf({ status: 'partial', accountsFailed: 2, entriesSkipped: 3 })).toEqual(['6 new · 2 accounts failed · 3 unreadable'])
  })
})

describe('sync history entries', () => {
  it('reads a fold of quiet scheduled syncs as one line with its time span and count', () => {
    const at = (time: string) => `2026-12-11T${time}:00Z` as IsoDateTime
    const folded = { run: run({ id: 'r9' as Uuid, trigger: 'scheduled', transactionsIngested: 0, requestedAt: at('14:00') }), runs: 3, from: at('08:00'), to: at('14:00') }
    const [view] = toSyncEntries([folded])
    expect(view).toMatchObject({ id: 'r9', at: at('14:00'), manual: false, status: 'succeeded', summary: '3 syncs · nothing new' })
    expect(view?.when).toBe(formatDateTimeSpan(at('08:00'), at('14:00')))
  })

  it('keeps a lone run in its own words', () => {
    expect(toSyncEntries([single({ trigger: 'manual' })])).toMatchObject([{ manual: true, summary: '6 new' }])
  })

  it('shows the five newest entries and says there are more when the list goes on', () => {
    const entries = toSyncEntries(Array.from({ length: 7 }, (_, index) => single({ id: `r${index}` as Uuid })))
    expect(recentSyncsOf(entries, false)).toMatchObject({ more: true, entries: entries.slice(0, 5) })
    expect(recentSyncsOf(entries.slice(0, 5), false)).toMatchObject({ more: false })
    expect(recentSyncsOf(entries.slice(0, 5), true)).toMatchObject({ more: true })
  })
})

describe('sync availability sentence', () => {
  it('words a cooldown and the daily limit as a wait with when the next sync can start', () => {
    const at = '2026-12-09T09:00:00Z' as IsoDateTime
    expect(availabilityOf('cooldown', at)).toEqual({ kind: 'waiting', sentence: 'Next sync in', until: at })
    expect(availabilityOf('daily_limit_reached', at)).toEqual({ kind: 'waiting', sentence: 'Daily limit reached · next sync in', until: at })
  })

  it('says why a sync cannot start when it cannot', () => {
    expect(availabilityOf('no_credentials', null)).toEqual({ kind: 'unavailable', sentence: 'Banking is not set up' })
    expect(availabilityOf('available', null)).toEqual({ kind: 'available' })
  })

  it('names the last sync, or that there was none', () => {
    expect(lastSyncOf(toSyncEntries([single({})])[0]?.at ?? null, Date.parse('2026-12-09T11:00:00Z'))).toBe('Last synced 3 hours ago')
    expect(lastSyncOf(null, 0)).toBe('Never synced')
  })
})
