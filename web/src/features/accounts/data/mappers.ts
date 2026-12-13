import type { Account, AttentionItem, BalanceGap, BankSession, DecimalString, HeldAccount, IsoDateTime } from '@/lib/contract/types'
import { formatDay, formatLocalDay } from '@/lib/dates/format'
import { absolute } from '@/lib/money/decimal'
import { formatMoney } from '@/lib/money/format'

export interface AccountView {
  id: string
  name: string
  ibanTail: string
  currency: string
  balanceReported: boolean
  balance: DecimalString | null
  trace: DecimalString[]
  gapNotice: string | null
}

export interface BankAccess {
  validUntil: IsoDateTime | null
  until: string | null
  ending: boolean
  ended: boolean
}

export interface BankGroupView {
  id: string
  name: string
  country: string
  access: BankAccess
  accounts: AccountView[]
}

function accessOf({ bankState, bankValidUntil }: BankSession): BankAccess {
  return {
    validUntil: bankValidUntil,
    until: formatLocalDay(bankValidUntil, true),
    ending: bankState === 'expiring',
    ended: bankState === 'expired' || bankState === 'revoked',
  }
}

function gapNoticeOf(gap: BalanceGap): string {
  const others = gap.others > 0 ? ` and ${gap.others} other ${gap.others === 1 ? 'gap' : 'gaps'}` : ''
  return `Missing about ${formatMoney(absolute(gap.amount), gap.currency)} since ${formatDay(gap.from)}${others}`
}

export function toAccountGapNotices(items: AttentionItem[]): Map<string, string> {
  const notices = new Map<string, string>()
  for (const item of items) {
    if (item.kind === 'balance_gap' && item.gap && item.account?.id) notices.set(item.account.id, gapNoticeOf(item.gap))
  }
  return notices
}

const flatTrace: DecimalString[] = ['0' as DecimalString, '0' as DecimalString]

export function accountView(account: Account, gapNotices: Map<string, string>): AccountView | null {
  if (!account.id || !account.currency) return null
  const balanceReported = !account.balanceIsFiller
  return {
    id: account.id,
    name: account.displayName,
    ibanTail: account.ibanTail,
    currency: account.currency,
    balanceReported,
    balance: balanceReported ? (account.currentBalance?.amount ?? null) : null,
    trace: balanceReported ? account.balanceHistory.map((balance) => balance.amount).filter((amount): amount is DecimalString => amount !== null) : flatTrace,
    gapNotice: gapNotices.get(account.id) ?? null,
  }
}

interface BankMembers {
  session: BankSession
  accounts: AccountView[]
}

export function toBankGroups(held: HeldAccount[], gapNotices: Map<string, string>): BankGroupView[] {
  const banks = new Map<string, BankMembers>()
  for (const { account, session } of held) {
    const view = accountView(account, gapNotices)
    const bank = banks.get(session.currentSessionId) ?? { session, accounts: [] }
    if (view !== null) bank.accounts.push(view)
    if (session.isCurrent) bank.session = session
    banks.set(session.currentSessionId, bank)
  }
  return [...banks.values()].flatMap(({ session, accounts }) => {
    const bank = bankGroupOf(session, accounts)
    return accounts.length === 0 && bank.access.ended ? [] : [bank]
  })
}

export function bankGroupOf(session: BankSession, accounts: AccountView[]): BankGroupView {
  return { id: session.currentSessionId, name: session.aspspName?.trim() || 'Bank', country: session.aspspCountry?.trim().toUpperCase() ?? '', access: accessOf(session), accounts }
}
