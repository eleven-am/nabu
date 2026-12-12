import type { DecimalString, Direction } from '@/lib/contract/types'
import { absolute, isUnavailable, type Unavailable } from './decimal'

const cache = new Map<string, Intl.NumberFormat>()

function formatter(currency: string, compact: boolean) {
  const key = `${currency}:${compact}`
  let existing = cache.get(key)
  if (!existing) {
    existing = new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
      currencyDisplay: 'narrowSymbol',
      notation: compact ? 'compact' : 'standard',
      maximumFractionDigits: compact ? 1 : 2,
      minimumFractionDigits: compact ? 0 : 2,
    })
    cache.set(key, existing)
  }
  return existing
}

export interface MoneyParts {
  sign: string
  symbol: string
  whole: string
  fraction: string
  label: string
}

export function formatMoney(amount: DecimalString | Unavailable, currency: string, compact = false): string {
  if (isUnavailable(amount)) return '—'
  return formatter(currency, compact).format(amount as unknown as number)
}

function signOf(amount: DecimalString, direction: Direction | undefined) {
  if (direction === 'credit') return '+'
  if (direction === 'debit') return '−'
  return amount.trim().startsWith('-') ? '−' : ''
}

export function moneyParts(amount: DecimalString, currency: string, direction?: Direction): MoneyParts {
  const unsigned = absolute(amount)
  const format = formatter(currency, false)
  let symbol = ''
  let whole = ''
  let fraction = ''
  for (const part of format.formatToParts(unsigned as unknown as number)) {
    if (part.type === 'currency') symbol = part.value
    else if (part.type === 'integer' || part.type === 'group') whole += part.value
    else if (part.type === 'decimal' || part.type === 'fraction') fraction += part.value
  }
  const sign = signOf(amount, direction)
  return { sign, symbol, whole, fraction, label: `${sign}${format.format(unsigned as unknown as number)}` }
}
