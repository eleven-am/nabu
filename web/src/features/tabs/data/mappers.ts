import type { DecimalString, IsoDate, LedgerEvent, Tab, Uuid } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { firstDayOf, monthOf } from '@/lib/dates/months'
import type { DocumentPeriod } from '@/lib/download/documentLinks'
import { toRow } from '@/features/transactions/data/mappers'

export interface TabSpent {
  amount: DecimalString
  currency: string
}

export interface TabListItemView {
  id: Uuid
  name: string
  summary: string
  spent: TabSpent[]
}

export interface TabDetailView {
  id: Uuid
  name: string
  note: string | null
  span: string
  spent: TabSpent[]
  count: number
  days: number
  printable: boolean
}

export interface SuggestionView {
  id: Uuid
  name: string
  detail: string
  amount: DecimalString
  currency: string
  direction: LedgerEvent['direction']
  picked: boolean
}

const noTransactions = 'No transactions yet'

export function countText(count: number) {
  return count === 1 ? '1 transaction' : `${count} transactions`
}

export function tabSpanOf({ first, last }: Pick<Tab, 'first' | 'last'>): string | null {
  if (first === null || last === null) return null
  if (first === last) return formatDay(first, true)
  return `${formatDay(first, first.slice(0, 4) !== last.slice(0, 4))} – ${formatDay(last, true)}`
}

function spentOf(tab: Tab): TabSpent[] {
  return tab.totals.filter((total) => Number(total.spent) !== 0).map((total) => ({ amount: total.spent, currency: total.currency }))
}

export function tabListItemOf(tab: Tab): TabListItemView {
  const span = tabSpanOf(tab)
  return { id: tab.id, name: tab.name, summary: span === null ? noTransactions : `${span} · ${countText(tab.count)}`, spent: spentOf(tab) }
}

export function tabDetailOf(tab: Tab): TabDetailView {
  return { id: tab.id, name: tab.name, note: tab.note, span: tabSpanOf(tab) ?? noTransactions, spent: spentOf(tab), count: tab.count, days: tab.days, printable: tab.count > 0 }
}

export function suggestionPeriodOf(tab: Pick<Tab, 'first' | 'last'> | null, chosen: Partial<DocumentPeriod>, today: IsoDate): DocumentPeriod {
  const to = chosen.to ?? tab?.last ?? today
  return { from: chosen.from ?? tab?.first ?? firstDayOf(monthOf(to)), to }
}

export function suggestionOf(event: LedgerEvent, picked: ReadonlySet<Uuid>): SuggestionView {
  const row = toRow(event)
  return { id: row.id, name: row.name, detail: `${row.when} · ${row.account}`, amount: row.amount, currency: row.currency, direction: row.direction, picked: picked.has(row.id) }
}
