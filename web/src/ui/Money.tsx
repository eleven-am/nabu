import type { DecimalString, Direction } from '@/lib/contract/types'
import { moneyParts } from '@/lib/money/format'
import { cx } from './cx'

interface MoneyProps {
  amount: DecimalString | null
  currency: string
  size?: 'hero' | 'large' | 'row' | 'small'
  direction?: Direction
  muted?: boolean
}

export function Money({ amount, currency, size = 'row', direction, muted }: MoneyProps) {
  if (amount === null) {
    return (
      <span className="text-ink-3">
        <span aria-hidden>—</span>
        <span className="sr-only">Amount unavailable</span>
      </span>
    )
  }
  const parts = moneyParts(amount, currency, direction)
  const tone = direction === 'credit' ? 'text-inflow' : muted ? 'text-ink-2' : 'text-ink'

  if (size === 'hero' || size === 'large') {
    return (
      <span className={cx('font-display figures font-extralight leading-none tracking-[-0.05em]', tone, size === 'hero' ? 'text-[64px] sm:text-[96px] lg:text-[120px]' : 'text-[34px] md:text-[44px]')}>
        <span aria-hidden className="mr-[0.12em] align-[0.42em] font-sans text-[0.26em] font-medium tracking-normal text-ink-2">
          {parts.sign}
          {parts.symbol}
        </span>
        <span aria-hidden>{parts.whole}</span>
        <span aria-hidden className="text-[0.48em] text-ink-3">{parts.fraction}</span>
        <span className="sr-only">{parts.label}</span>
      </span>
    )
  }

  return (
    <span className={cx('figures whitespace-nowrap', tone, size === 'small' ? 'text-[12px]' : 'text-[14px]')}>
      <span aria-hidden className="text-ink-3">
        {parts.sign}
        {parts.symbol}
      </span>
      <span aria-hidden>{parts.whole}</span>
      <span aria-hidden className="text-ink-2">{parts.fraction}</span>
      <span className="sr-only">{parts.label}</span>
    </span>
  )
}
