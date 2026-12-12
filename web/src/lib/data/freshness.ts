import type { HeldAccount } from '@/lib/contract/types'

const SOONEST_REFRESH_MS = 1_000

export function refreshDelayOf(answer: { fetchedAt: number; expiresAt: number | null }, changedAt: number | undefined, now: number): number | false {
  if (changedAt !== undefined && changedAt > answer.fetchedAt) return SOONEST_REFRESH_MS
  if (answer.expiresAt === null) return false
  return Math.max(answer.expiresAt - now, SOONEST_REFRESH_MS)
}

function nextLocalMidnightOf(instant: number): number {
  const day = new Date(instant)
  return new Date(day.getFullYear(), day.getMonth(), day.getDate() + 1).getTime()
}

export function turnsOverAtLocalMidnight(_: unknown, fetchedAt: number): number {
  return nextLocalMidnightOf(fetchedAt)
}

export function earliestOf(instants: readonly (string | null)[]): number | null {
  const known = instants.flatMap((instant) => (instant === null ? [] : [Date.parse(instant)]))
  return known.length === 0 ? null : Math.min(...known)
}

export function firstBankStateChange(held: readonly HeldAccount[]): number | null {
  return earliestOf(held.flatMap(({ session }) => session.bankStateChanges))
}
