import type { IsoDateTime, SyncAvailabilityState, SyncHistoryEntry, SyncRun, SyncStatus } from '@/lib/contract/types'
import { formatDateTime, formatDateTimeSpan, formatRelative } from '@/lib/dates/format'

export const RECENT_SYNC_COUNT = 5

export interface SyncEntryView {
  id: string
  at: IsoDateTime
  when: string
  manual: boolean
  status: SyncStatus
  summary: string
}

const codeWording: Record<string, string> = {
  budget_exhausted: 'daily limit reached',
  bank_daily_limit: "stopped by the bank's daily limit",
  psu_headers_incomplete: 'the bank wanted browser details nabu could not send',
}

function wordingOf(code: string) {
  return codeWording[code] ?? code.replaceAll('_', ' ')
}

function summaryOf(run: SyncRun) {
  if (run.status === 'failed') return run.errorCode ? wordingOf(run.errorCode) : 'failed'
  if (run.status === 'running' && run.errorCode === 'bank_daily_limit') return "waiting for the bank's daily limit"
  if (run.status === 'queued' || run.status === 'running') return run.status
  const parts = [`${run.transactionsIngested ?? 0} new`]
  if (run.accountsFailed) parts.push(`${run.accountsFailed} ${run.accountsFailed === 1 ? 'account' : 'accounts'} failed`)
  if (run.entriesSkipped) parts.push(`${run.entriesSkipped} unreadable`)
  if (run.status === 'partial' && run.errorCode && run.errorCode !== 'entries_skipped') parts.push(wordingOf(run.errorCode))
  return parts.join(' · ')
}

function entryViewOf({ run, runs, from, to }: SyncHistoryEntry): SyncEntryView {
  const at = run.requestedAt
  if (runs > 1) return { id: run.id, at, when: formatDateTimeSpan(from, to), manual: false, status: run.status, summary: `${runs} syncs · nothing new` }
  return { id: run.id, at, when: formatDateTime(at), manual: run.trigger === 'manual', status: run.status, summary: summaryOf(run) }
}

export function toSyncEntries(entries: SyncHistoryEntry[]): SyncEntryView[] {
  return entries.map(entryViewOf)
}

export interface RecentSyncsView {
  entries: SyncEntryView[]
  more: boolean
}

export function recentSyncsOf(entries: SyncEntryView[], hasMorePages: boolean): RecentSyncsView {
  return { entries: entries.slice(0, RECENT_SYNC_COUNT), more: hasMorePages || entries.length > RECENT_SYNC_COUNT }
}

export type SyncAvailabilityView = { kind: 'available' } | { kind: 'waiting'; sentence: string; until: IsoDateTime | null } | { kind: 'unavailable'; sentence: string }

export interface SyncStatusView {
  last: string
  availability: SyncAvailabilityView
}

const unavailableWording: Record<'no_credentials' | 'no_active_session' | 'read_only', string> = {
  no_credentials: 'Banking is not set up',
  no_active_session: 'No bank is connected',
  read_only: 'Sync is not available',
}

export function availabilityOf(state: SyncAvailabilityState, availableAt: IsoDateTime | null): SyncAvailabilityView {
  if (state === 'available') return { kind: 'available' }
  if (state === 'cooldown') return { kind: 'waiting', sentence: 'Next sync in', until: availableAt }
  if (state === 'daily_limit_reached') return { kind: 'waiting', sentence: 'Daily limit reached · next sync in', until: availableAt }
  return { kind: 'unavailable', sentence: unavailableWording[state] }
}

export function lastSyncOf(at: IsoDateTime | null, now: number) {
  return at ? `Last synced ${formatRelative(at, now)}` : 'Never synced'
}
