import { useNow } from '@/lib/clock/clock'
import { formatCountdown } from '@/lib/dates/format'

export function useCountdown(until: string | null) {
  const now = useNow('second')
  if (until === null) return { done: true, label: '' }
  const remaining = Date.parse(until) - now
  return { done: remaining <= 0, label: formatCountdown(remaining) }
}
