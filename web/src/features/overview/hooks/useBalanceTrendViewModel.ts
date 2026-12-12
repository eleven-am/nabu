import { useMemo } from 'react'
import { useNabuQuery, viewOf } from '@/lib/data/hooks'
import type { FlowRange, Frame } from '../data/flow'
import { toTrendLine, trendWindowOf } from '../data/trend'

export function useBalanceTrendViewModel(currency: string, frame: Frame, range: FlowRange, enabled: boolean) {
  const window = useMemo(() => trendWindowOf(frame, range), [frame, range])
  const trends = useNabuQuery('balanceTrend', window, enabled)
  return useMemo(() => viewOf(trends, (data) => toTrendLine(data, currency, window.step)), [trends, currency, window.step])
}
