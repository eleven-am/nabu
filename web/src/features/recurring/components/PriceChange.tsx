import { cx } from '@/ui/cx'
import type { SeriesView } from '../data/mappers'

export function PriceChange({ change }: { change: SeriesView['priceChange'] }) {
  if (change === null) return null
  return <span className={cx('block text-[12px]', change.tone === 'up' ? 'text-cat-amber' : 'text-inflow')}>{change.text}</span>
}
