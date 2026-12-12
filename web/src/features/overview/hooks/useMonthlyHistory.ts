import { useMemo } from 'react'
import { useNabuQuery, viewOf } from '@/lib/data/hooks'
import { HISTORY_MONTHS } from '../data/history'

export function useMonthlyHistory() {
  const totals = useNabuQuery('monthlyHistory', { months: HISTORY_MONTHS })
  const view = useMemo(() => viewOf(totals, () => ({})), [totals])
  return { history: totals.data, view }
}
