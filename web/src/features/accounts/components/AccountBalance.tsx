import { Money } from '@/ui/Money'
import type { AccountView } from '../data/mappers'

export function AccountBalance({ account }: { account: AccountView }) {
  if (!account.balanceReported) return null
  if (account.balance === null) return <span className="text-[13px] text-ink-3">No balance yet</span>
  return <Money amount={account.balance} currency={account.currency} />
}
