import type { AttentionItem, BalanceGap, CurrencyHolding, DecimalString } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { absolute, sign } from '@/lib/money/decimal'
import { formatMoney } from '@/lib/money/format'

export interface HoldingView {
  currency: string
  total: DecimalString
  accountsWithoutBalance: number
}

export interface HoldingSelection {
  active: HoldingView
  others: HoldingView[]
  currencies: string[]
}

export interface AttentionView {
  text: string
  to: '/accounts'
}

function holdingViewOf(holding: CurrencyHolding): HoldingView {
  return { currency: holding.currency, total: holding.total, accountsWithoutBalance: holding.accountsWithoutBalance }
}

export function toHoldingSelection(holdings: CurrencyHolding[], requestedCurrency?: string): HoldingSelection | null {
  const chosen = holdings.find((holding) => holding.currency === requestedCurrency) ?? holdings.find((holding) => holding.isDefault)
  if (!chosen) return null
  return {
    active: holdingViewOf(chosen),
    others: holdings.filter((holding) => holding.currency !== chosen.currency).map(holdingViewOf),
    currencies: holdings.map((holding) => holding.currency),
  }
}

function sentenceFor(item: AttentionItem): AttentionView | null {
  const account = item.account?.displayName ?? 'An account'
  const bank = item.bankSession?.aspspName ?? 'A bank'
  switch (item.kind) {
    case 'consent_expiring':
      return { text: `${bank} needs reconnecting soon`, to: '/accounts' }
    case 'consent_expired':
      return { text: `${bank} needs reconnecting`, to: '/accounts' }
    case 'consent_revoked':
      return { text: `${bank} ended the connection and needs reconnecting`, to: '/accounts' }
    case 'sync_failed':
      return { text: 'The last sync failed', to: '/accounts' }
    case 'sync_partial':
      return { text: 'The last sync was incomplete', to: '/accounts' }
    case 'account_currency_unusable':
      return { text: `${account} has no currency`, to: '/accounts' }
    case 'balance_gap':
      return item.gap ? { text: balanceGapSentence(account, item.gap), to: '/accounts' } : null
  }
}

function balanceGapSentence(account: string, gap: BalanceGap): string {
  const movement = sign(gap.amount) < 0 ? 'left' : 'arrived'
  const more = gap.others > 0 ? ` and ${gap.others} more` : ''
  return `${account}: ${formatMoney(absolute(gap.amount), gap.currency)} ${movement} around ${formatDay(gap.from)} without a transaction${more}`
}

export function toAttention(items: AttentionItem[]): { first: AttentionView; more: number } | null {
  const [first, ...rest] = items.map(sentenceFor).filter((view): view is AttentionView => view !== null)
  return first ? { first, more: rest.length } : null
}
