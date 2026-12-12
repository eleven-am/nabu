import { Money } from '@/ui/Money'
import type { TabSpent } from '../data/mappers'

export function SpentTotals({ spent, size = 'row' }: { spent: TabSpent[]; size?: 'row' | 'large' }) {
  if (spent.length === 0) return <span className="text-[14px] text-ink-3">Nothing spent</span>
  return (
    <span className="flex flex-wrap items-baseline justify-end gap-x-4">
      {spent.map((total) => (
        <Money key={total.currency} amount={total.amount} currency={total.currency} direction="debit" size={size} />
      ))}
    </span>
  )
}
