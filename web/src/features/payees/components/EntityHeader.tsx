import type { ReactNode } from 'react'
import type { DecimalString, Direction } from '@/lib/contract/types'
import { Money } from '@/ui/Money'
import { PayeeLink } from './PayeeLink'

interface EntityHeaderProps {
  name: string
  mark: ReactNode
  payeeKey?: string | null
  detail?: ReactNode
  amount?: { amount: DecimalString; currency: string; direction?: Direction }
  children?: ReactNode
}

export function EntityHeader({ name, mark, payeeKey = null, detail, amount, children }: EntityHeaderProps) {
  const identity = (
    <>
      {mark}
      <span className="min-w-0">
        <h2 className="truncate text-[22px] font-normal leading-tight tracking-[-0.02em] text-ink">{name}</h2>
        {detail ? <span className="mt-0.5 flex min-w-0 items-center gap-2 text-[13px] text-ink-3">{detail}</span> : null}
      </span>
    </>
  )
  return (
    <header>
      {payeeKey ? (
        <PayeeLink payeeKey={payeeKey} name={name} className="-m-1 flex items-center gap-3.5 p-1">
          {identity}
        </PayeeLink>
      ) : (
        <div className="flex items-center gap-3.5">{identity}</div>
      )}
      {amount ? (
        <div className="mt-4">
          <Money amount={amount.amount} currency={amount.currency} direction={amount.direction} size="large" />
        </div>
      ) : null}
      {children}
    </header>
  )
}
