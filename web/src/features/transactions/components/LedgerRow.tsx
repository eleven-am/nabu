import type { ReactNode } from 'react'
import type { DecimalString, Direction } from '@/lib/contract/types'
import { MerchantMark } from '@/ui/MerchantMark'
import { Money } from '@/ui/Money'
import { cx } from '@/ui/cx'
import { PayeeLink } from '@/features/payees/components/PayeeLink'

interface LedgerRowProps {
  name: string
  detail: ReactNode
  amount: DecimalString
  currency: string
  direction?: Direction
  muted?: boolean
  mark?: { logoUrl: string | null; color: string }
  payeeKey?: string | null
  note?: ReactNode
  aside?: ReactNode
  onOpen?: () => void
  openLabel?: string
}

export function LedgerRow({ name, detail, amount, currency, direction, muted = false, mark, payeeKey = null, note, aside, onOpen, openLabel }: LedgerRowProps) {
  const markNode = mark ? <MerchantMark logoUrl={mark.logoUrl} color={mark.color} /> : null
  return (
    <li className={cx('group relative -mx-3 flex items-center gap-3.5 rounded-xl px-3 py-2.5', onOpen && 'transition-colors hover:bg-ink/[0.03]')}>
      {markNode && payeeKey ? (
        <PayeeLink payeeKey={payeeKey} name={name} decorative className="relative z-10 rounded-full">
          {markNode}
        </PayeeLink>
      ) : (
        markNode
      )}
      <span className="min-w-0 flex-1">
        {payeeKey ? (
          <PayeeLink payeeKey={payeeKey} name={name} className={cx('relative z-10 block w-fit max-w-full truncate text-[14px]', muted ? 'text-ink-2' : 'text-ink')}>
            {name}
          </PayeeLink>
        ) : (
          <span className={cx('block truncate text-[14px]', muted ? 'text-ink-2' : 'text-ink')}>{name}</span>
        )}
        {onOpen ? (
          <button
            type="button"
            onClick={onOpen}
            aria-label={openLabel}
            className="block w-full truncate text-left text-[12px] text-ink-3 outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-2 focus-visible:after:ring-ink/20"
          >
            {detail}
          </button>
        ) : (
          <span className="block truncate text-[12px] text-ink-3">{detail}</span>
        )}
        {note}
      </span>
      <span className="flex shrink-0 flex-col items-end gap-1">
        <Money amount={amount} currency={currency} direction={direction} muted={muted} />
        {aside ? <span className="relative z-10">{aside}</span> : null}
      </span>
    </li>
  )
}
