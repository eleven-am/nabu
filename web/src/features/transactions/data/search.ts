import { z } from 'zod'
import type { IsoDate, TransactionFilter, Uuid } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { firstDayOf, monthOf } from '@/lib/dates/months'
import type { DocumentPeriod } from '@/lib/download/documentLinks'
import { linkSearch, payeeKeyParam, searchTextParam } from '@/lib/routing/search'
import { uncategorized, type CategoryOption } from '@/features/categories/catalogue'
import { amountPattern } from '@/lib/money/amountEntry'
import type { Option } from './mappers'

const isoDate = z.string().regex(/^\d{4}-\d{2}-\d{2}$/)
const decimal = z.string().regex(amountPattern)

export const transactionSearch = linkSearch({
  account: z.string().uuid(),
  direction: z.enum(['credit', 'debit']),
  from: isoDate,
  to: isoDate,
  min: decimal,
  max: decimal,
  q: searchTextParam,
  category: z.union([z.string().uuid(), z.literal('none')]),
  payee: payeeKeyParam,
})

export type TransactionSearch = z.infer<typeof transactionSearch>

export function filterOf(search: TransactionSearch): TransactionFilter {
  return {
    accountID: search.account as TransactionFilter['accountID'],
    direction: search.direction,
    from: search.from as TransactionFilter['from'],
    to: search.to as TransactionFilter['to'],
    min: search.min as TransactionFilter['min'],
    max: search.max as TransactionFilter['max'],
    text: search.q,
    category: search.category as TransactionFilter['category'],
    payee: search.payee,
  }
}

export function statementPeriodOf(filter: TransactionFilter, today: IsoDate): DocumentPeriod {
  const to = filter.to ?? today
  return { from: filter.from ?? firstDayOf(monthOf(to)), to }
}

export function payeeSearchOf(payeeKey: string): TransactionSearch {
  return { payee: payeeKey }
}

export interface FilterChip {
  label: string
  clears: (keyof TransactionSearch)[]
}

function periodLabel(from: string | undefined, to: string | undefined) {
  const day = (date: string) => formatDay(date as IsoDate, true)
  if (from && to) return `${day(from)} – ${day(to)}`
  if (from) return `From ${day(from)}`
  return to ? `Until ${day(to)}` : null
}

function amountLabel(min: string | undefined, max: string | undefined) {
  if (min && max) return `Amount ${min} – ${max}`
  if (min) return `Amount over ${min}`
  return max ? `Amount under ${max}` : null
}

export function filterChipsOf(search: TransactionSearch, accounts: Option[], categories: CategoryOption[], payeeName: string | null): FilterChip[] {
  const chips: FilterChip[] = []
  const period = periodLabel(search.from, search.to)
  if (period) chips.push({ label: period, clears: ['from', 'to'] })
  if (search.direction) chips.push({ label: search.direction === 'debit' ? 'Money out' : 'Money in', clears: ['direction'] })
  if (search.account) chips.push({ label: accounts.find((account) => account.id === search.account)?.label ?? 'One account', clears: ['account'] })
  if (search.category) {
    const label = search.category === 'none' ? uncategorized.name : (categories.find((category) => category.id === search.category)?.name ?? 'One category')
    chips.push({ label, clears: ['category'] })
  }
  if (search.payee) chips.push({ label: payeeName ?? 'One payee', clears: ['payee'] })
  const amount = amountLabel(search.min, search.max)
  if (amount) chips.push({ label: amount, clears: ['min', 'max'] })
  return chips
}

export function endLabelOf(search: TransactionSearch, chips: FilterChip[]) {
  return chips.length > 0 || search.q ? 'That is everything matching these filters.' : 'That is everything.'
}

export const transactionSheetSearch = linkSearch({ transactionSheet: z.string().uuid() })

interface ViewedLocation {
  pathname: string
  search: { account?: string; accountSheet?: string }
}

export function viewedAccountOf({ pathname, search }: ViewedLocation): Uuid | null {
  const viewed = search.accountSheet ?? (pathname === '/transactions' ? search.account : undefined)
  return (viewed ?? null) as Uuid | null
}
