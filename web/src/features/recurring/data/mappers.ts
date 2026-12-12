import type {
  BillShortfall,
  CurrencyTotal,
  DecimalString,
  IsoDate,
  RecurringEntry,
  RecurringFrequency,
  RecurringGroupKind,
  RecurringPayment,
  RecurringPricing,
  RecurringSeries,
  RecurringStanding,
  RecurringTotalKind,
  RecurringView,
  UpcomingBillsResult,
  Uuid,
} from '@/lib/contract/types'
import { formatMoney } from '@/lib/money/format'
import { compare } from '@/lib/money/decimal'
import { formatDate, formatDay, formatMonth, formatRelativeDay } from '@/lib/dates/format'
import { labelOf } from '@/features/categories/catalogue'

export interface SeriesView {
  id: Uuid
  payeeKey: string
  name: string
  currency: string
  amount: DecimalString
  cadence: string
  priceTerms: string
  pricing: RecurringPricing
  nextExpected: IsoDate
  lastSeen: IsoDate
  standing: RecurringStanding
  timing: string
  terms: string
  line: string
  hidden: boolean
  markedByYou: boolean
  priceChange: { text: string; tone: 'up' | 'down' } | null
  logoUrl: string | null
  category: { name: string; color: string }
}

const cadences: Record<RecurringFrequency, string> = { monthly: 'Monthly', quarterly: 'Every quarter', yearly: 'Yearly' }

export function noLongerRecurring(name: string) {
  return { success: `${name} is no longer recurring`, failure: `${name} could not be changed. Try again.` }
}

export function recurringAgain(name: string) {
  return { success: `${name} is recurring again`, failure: `${name} could not be changed. Try again.` }
}

function priceChangeOf(entry: RecurringSeries, today: IsoDate): SeriesView['priceChange'] {
  const change = entry.priceChange
  if (change === null) return null
  const direction = compare(entry.amount, change.from)
  if (direction === 0) return null
  return {
    text: `Was ${formatMoney(change.from, entry.currency)} · now ${formatMoney(entry.amount, entry.currency)} since ${formatDate(change.changedOn, today)}`,
    tone: direction > 0 ? 'up' : 'down',
  }
}

function recentPriceChangeOf(entry: RecurringSeries, today: IsoDate): SeriesView['priceChange'] {
  return entry.priceChangeRecent ? priceChangeOf(entry, today) : null
}

function timingOf(entry: RecurringSeries, today: IsoDate): string {
  const next = formatDate(entry.nextExpected, today)
  switch (entry.timing) {
    case 'upcoming':
      return `next ${formatRelativeDay(entry.nextExpected, today)}, ${next}`
    case 'awaiting':
      return `expected ${next}`
    case 'overdue':
      return `Overdue since ${next}`
    case 'paid':
      return `paid ${formatDate(entry.lastSeen, today)} · next ${next}`
    case 'ended':
      return `Ended · last paid ${formatDate(entry.lastSeen, today)}`
  }
}

function priceTermsOf(entry: RecurringSeries) {
  return entry.pricing === 'varying' ? 'amount varies' : `${formatMoney(entry.amount, entry.currency)} each time`
}

function toView(entry: RecurringSeries, priceChange: SeriesView['priceChange'], today: IsoDate): SeriesView {
  return {
    id: entry.id,
    payeeKey: entry.payeeKey,
    name: entry.name,
    currency: entry.currency,
    amount: entry.amount,
    cadence: cadences[entry.frequency],
    priceTerms: priceTermsOf(entry),
    pricing: entry.pricing,
    nextExpected: entry.nextExpected,
    lastSeen: entry.lastSeen,
    standing: entry.standing,
    timing: timingOf(entry, today),
    terms: `${cadences[entry.frequency]} · ${priceTermsOf(entry)}`,
    line: `${cadences[entry.frequency]} · ${priceTermsOf(entry)} · ${timingOf(entry, today)}`,
    hidden: entry.status === 'dismissed',
    markedByYou: entry.origin === 'user',
    priceChange,
    logoUrl: entry.logo?.url ?? null,
    category: labelOf(entry.category),
  }
}

function listRowOf(entry: RecurringSeries, today: IsoDate): SeriesView {
  return toView(entry, recentPriceChangeOf(entry, today), today)
}

export function seriesDetailOf(entry: RecurringSeries, today: IsoDate): SeriesView {
  return toView(entry, priceChangeOf(entry, today), today)
}

export interface PaymentView {
  id: Uuid
  when: string
  amount: DecimalString
  currency: string
  account: string
}

export function paymentsOf(payments: RecurringPayment[]): PaymentView[] {
  return payments.map((payment) => ({ id: payment.id, when: formatDay(payment.date, true), amount: payment.amount, currency: payment.currency, account: payment.accountName }))
}

export const recurringFilters = ['due', 'maybe'] as const

export type RecurringFilter = (typeof recurringFilters)[number] | 'all'

export const recurringFilterOptions: { value: RecurringFilter; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'due', label: 'Due this month' },
  { value: 'maybe', label: 'Maybe' },
]

export interface HiddenSeriesView {
  id: Uuid
  name: string
}

export interface SeriesGroupView {
  kind: Exclude<RecurringGroupKind, 'hidden'>
  title: string
  paid: boolean
  entries: SeriesView[]
}

export interface SummaryLineView {
  kind: RecurringTotalKind
  label: string
  muted: boolean
  totals: CurrencyTotal[]
  omitted: string | null
}

export interface RecurringPageView {
  groups: SeriesGroupView[]
  summary: SummaryLineView[]
  hidden: HiddenSeriesView[]
  hiddenCount: number
  searching: boolean
  matched: number
  following: number
}

function groupTitleOf(kind: Exclude<RecurringGroupKind, 'hidden'>, month: string): string {
  switch (kind) {
    case 'to_pay':
      return `Still to pay in ${month}`
    case 'paid':
      return `Paid in ${month}`
    case 'later':
      return 'Later'
    case 'maybe':
      return 'Maybe'
    case 'ended':
      return 'Ended'
    case 'matches':
      return 'Matches'
  }
}

function summaryLabelOf(kind: RecurringTotalKind, month: string): string {
  switch (kind) {
    case 'to_pay':
      return `Still to pay in ${month}`
    case 'paid':
      return 'Paid so far'
    case 'month':
      return `${month} in total`
    case 'maybe':
      return 'Maybe'
  }
}

function moreCurrenciesNote(count: number): string | null {
  return count > 0 ? `and ${count} more ${count === 1 ? 'currency' : 'currencies'} not shown` : null
}

function shownGroupOf(kind: RecurringGroupKind): kind is Exclude<RecurringGroupKind, 'hidden'> {
  return kind !== 'hidden'
}

export function recurringPageOf(view: RecurringView, entries: RecurringEntry[], today: IsoDate): RecurringPageView | null {
  if (view.empty) return null
  const month = formatMonth(Number(view.month.slice(0, 4)), Number(view.month.slice(5, 7)))
  return {
    groups: view.groups.filter(shownGroupOf).map((kind) => ({
      kind,
      title: groupTitleOf(kind, month),
      paid: kind === 'paid' || kind === 'ended',
      entries: entries.flatMap((entry) => (entry.group === kind ? [listRowOf(entry.series, today)] : [])),
    })),
    summary: view.summary.map((line) => ({
      kind: line.kind,
      label: summaryLabelOf(line.kind, month),
      muted: line.kind !== 'to_pay' && line.kind !== 'maybe',
      totals: line.totals,
      omitted: moreCurrenciesNote(line.omitted),
    })),
    hidden: entries.flatMap((entry) => (entry.group === 'hidden' ? [{ id: entry.series.id, name: entry.series.name }] : [])),
    hiddenCount: view.hidden,
    searching: view.searching,
    matched: view.matched,
    following: view.following,
  }
}

export interface UpcomingLine {
  key: string
  text: string
}

export interface UpcomingBillsView {
  due: UpcomingLine[]
  shortfalls: UpcomingLine[]
  notices: UpcomingLine[]
}

function shortfallLine(shortfall: BillShortfall, currency: string): UpcomingLine {
  return {
    key: `${shortfall.accountId}-${currency}`,
    text: `${shortfall.accountName} may not cover ${formatMoney(shortfall.due, currency)} due (balance ${formatMoney(shortfall.balance, currency)})`,
  }
}

function omittedShortfallsLine(count: number, currency: string): UpcomingLine[] {
  if (count === 0) return []
  return [{ key: `omitted-${currency}`, text: `${count} more ${count === 1 ? 'account' : 'accounts'} may not cover bills due in ${currency}` }]
}

function omittedCurrenciesLine(count: number): UpcomingLine[] {
  if (count === 0) return []
  return [{ key: 'omitted-currencies', text: `Bills in ${count} more ${count === 1 ? 'currency are' : 'currencies are'} not shown` }]
}

export function toUpcomingBills({ currencies, omittedCurrencies }: UpcomingBillsResult): UpcomingBillsView | null {
  if (currencies.length === 0 && omittedCurrencies === 0) return null
  return {
    due: currencies.map((entry) => ({ key: entry.currency, text: `${formatMoney(entry.total, entry.currency)} due in the next ${entry.windowDays} days` })),
    shortfalls: currencies.flatMap((entry) => entry.shortfalls.map((shortfall) => shortfallLine(shortfall, entry.currency))),
    notices: [...currencies.flatMap((entry) => omittedShortfallsLine(entry.omittedShortfalls, entry.currency)), ...omittedCurrenciesLine(omittedCurrencies)],
  }
}
