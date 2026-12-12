import type { AccountOption, AliasSource, BankLine, MonthTotal, RecurringOffer, Category, CategoryReason, DecimalString, Direction, EventDoubt, EventKind, IsoDate, LedgerEvent, MoveKind, Uuid } from '@/lib/contract/types'
import { formatDate, formatDay, formatMonth } from '@/lib/dates/format'
import { monthKey, monthOf } from '@/lib/dates/months'
import { formatMoney } from '@/lib/money/format'
import { labelOf, type CategoryLabel } from '@/features/categories/catalogue'
import { doubtNote, groupedSentence } from './reasons'

export interface BankLineView {
  id: Uuid
  account: string
  date: IsoDate
  when: string
  amount: DecimalString
  currency: string
  direction: Direction
  text: string
}

export interface PayeeMergeView {
  payeeKey: string
  name: string
  source: AliasSource
}

export interface TransactionRowView {
  id: Uuid
  faceRecordId: Uuid
  kind: EventKind
  name: string
  detail: string
  amount: DecimalString
  currency: string
  direction: Direction
  shownDirection: Direction | null
  category: Category | null
  categoryLabel: CategoryLabel
  categoryReason: CategoryReason
  openLabel: string
  logoUrl: string | null
  payeeKey: string | null
  date: IsoDate
  when: string
  pending: boolean
  filedByPayee: boolean
  accountId: Uuid
  account: string
  why: string | null
  doubt: EventDoubt
  doubtNote: string | null
  payeeMerge: PayeeMergeView | null
  lineCount: number
  counterAccountID: Uuid | null
  recurringOffer: RecurringOffer
}

export interface DayGroupView {
  date: IsoDate
  heading: string
  rows: TransactionRowView[]
}

export interface MonthTotalLine {
  currency: string
  text: string
}

export interface MonthGroupView {
  month: string
  heading: string
  totals: MonthTotalLine[] | null
  days: DayGroupView[]
}

export interface MonthGroupInputs {
  events: LedgerEvent[]
  today: IsoDate
  totals: MonthTotal[] | null
}

const MOVE_KIND_NOTES: Record<Exclude<MoveKind, 'none'>, string> = {
  transfer: 'Transfer',
  cardBill: 'Card bill',
  topUp: 'Top-up',
  exchange: 'Exchange',
  returnedDebit: 'Returned direct debit',
}

const UNKNOWN_OTHER_SIDE = 'Unknown account'

export function moveName(event: LedgerEvent) {
  const to = event.counterAccountName ?? (event.counterLabel || UNKNOWN_OTHER_SIDE)
  return `${event.accountName} → ${to}`
}

export function exchangeNote(event: LedgerEvent) {
  if (event.counterAmount === null || event.counterCurrency === null) return null
  return `became ${formatMoney(event.counterAmount, event.counterCurrency)}`
}

function kindNote(event: LedgerEvent) {
  if (event.kind === 'move') return event.moveKind === 'none' ? 'Move' : MOVE_KIND_NOTES[event.moveKind]
  return event.kind === 'refund' ? 'Refund' : null
}

export function bankLineOf(line: BankLine): BankLineView {
  return { id: line.id, account: line.accountName, date: line.date, when: formatDay(line.date, true), amount: line.amount, currency: line.currency, direction: line.direction, text: line.text || 'No text from the bank' }
}

export function toRow(event: LedgerEvent): TransactionRowView {
  const accountNote = event.kind === 'move' ? null : event.accountName
  const name = event.kind === 'move' ? moveName(event) : event.payeeName
  return {
    id: event.id,
    faceRecordId: event.faceRecordID,
    kind: event.kind,
    name,
    detail: [kindNote(event), accountNote, exchangeNote(event), event.pending ? 'Pending' : null, event.doubt === 'none' ? null : 'Needs a look'].filter(Boolean).join(' · '),
    amount: event.amount,
    currency: event.currency,
    direction: event.direction,
    shownDirection: event.shownDirection,
    category: event.category,
    categoryLabel: labelOf(event.category),
    categoryReason: event.categoryReason,
    openLabel: `${name}, ${formatMoney(event.amount, event.currency)}, ${labelOf(event.category).name}`,
    logoUrl: event.logo?.url ?? null,
    payeeKey: event.payeeKey === '' ? null : event.payeeKey,
    date: event.date,
    when: formatDay(event.date, true),
    pending: event.pending,
    filedByPayee: event.kind !== 'move' && event.payeeKey !== '',
    accountId: event.accountID,
    account: event.accountName,
    why: groupedSentence(event.kind, event.groupedBy, event.lineCount),
    doubt: event.doubt,
    doubtNote: doubtNote(event.doubt),
    payeeMerge: event.payeeMerge,
    lineCount: event.lineCount,
    counterAccountID: event.counterAccountID,
    recurringOffer: event.recurringOffer,
  }
}

function totalTextOf({ spent, received, currency }: MonthTotal): string {
  const figures = [spent === null ? null : `spent ${formatMoney(spent, currency)}`, received === null ? null : `received ${formatMoney(received, currency)}`]
  return figures.filter((figure) => figure !== null).join(' · ')
}

function totalLinesOf(totals: MonthTotal[], month: string): MonthTotalLine[] {
  return totals
    .filter((total) => monthKey(monthOf(total.month)) === month)
    .map((total) => ({ currency: total.currency, text: totalTextOf(total) }))
}

function monthGroupOf(date: IsoDate, totals: MonthTotal[] | null): MonthGroupView {
  const month = monthOf(date)
  const key = monthKey(month)
  return { month: key, heading: `${formatMonth(month.year, month.month)} ${month.year}`, totals: totals && totalLinesOf(totals, key), days: [] }
}

export function groupByMonth({ events, today, totals }: MonthGroupInputs): MonthGroupView[] {
  const months: MonthGroupView[] = []
  for (const event of events) {
    const row = toRow(event)
    let month = months.at(-1)
    if (month?.month !== monthKey(monthOf(event.date))) {
      month = monthGroupOf(event.date, totals)
      months.push(month)
    }
    const day = month.days.at(-1)
    if (day && day.date === event.date) day.rows.push(row)
    else month.days.push({ date: event.date, heading: formatDate(event.date, today), rows: [row] })
  }
  return months
}

export interface Option {
  id: string
  label: string
}

export function toAccountOptions(accounts: AccountOption[]): Option[] {
  return accounts.map((account) => ({ id: account.id, label: account.name }))
}

