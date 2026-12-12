import { useMemo } from 'react'
import { useNabuQuery, viewOf } from '@/lib/data/hooks'
import { toUpcomingBills } from '../data/mappers'

export function useUpcomingBillsViewModel() {
  const upcomingBills = useNabuQuery('upcomingBills', undefined)
  return useMemo(() => viewOf(upcomingBills, toUpcomingBills), [upcomingBills])
}
