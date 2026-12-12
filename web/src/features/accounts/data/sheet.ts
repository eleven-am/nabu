import type { DecimalString, HeldAccount as HeldBankAccount, IsoDate, TransactionGroup, TrendStep } from '@/lib/contract/types'
import { addMonths, firstDayOf, monthKey, monthOf, monthsBetween, type CalendarMonth } from '@/lib/dates/months'
import { monthColumnOf, type FlowLabels } from '@/lib/charts/flowColumns'
import type { FlowColumn } from '@/ui/FlowBars'
import type { SegmentOption } from '@/ui/Segmented'
import type { AccountChart, BalanceSpan } from '../state/sheet'
import { accountView, bankGroupOf, type AccountView, type BankGroupView } from './mappers'

export interface AccountSpanRange {
  months: CalendarMonth[]
  from: IsoDate
  to: IsoDate
  step: TrendStep
}

export interface FlowChart {
  columns: FlowColumn[]
}

export interface AccountCharts {
  options: SegmentOption<AccountChart>[]
  shown: AccountChart
}

export interface HeldAccount {
  account: AccountView
  bank: BankGroupView
}

export const balanceSpans: SegmentOption<BalanceSpan>[] = [
  { value: '3m', label: '3 months' },
  { value: '6m', label: '6 months' },
  { value: '12m', label: '12 months' },
  { value: 'all', label: 'All' },
]

const accountCharts: SegmentOption<AccountChart>[] = [
  { value: 'balance', label: 'Balance' },
  { value: 'flows', label: 'In and out' },
  { value: 'transfers', label: 'Between accounts' },
]

export interface AvailableCharts {
  balance: boolean
  transfers: boolean
}

const spanMonths: Record<Exclude<BalanceSpan, 'all'>, number> = { '3m': 3, '6m': 6, '12m': 12 }

const spanSteps: Record<BalanceSpan, TrendStep> = { '3m': 'day', '6m': 'week', '12m': 'week', all: 'month' }

const transferLabels: FlowLabels = { received: 'Moved in', spent: 'Moved out' }

const ZERO = '0' as DecimalString

export function spanRangeOf(span: BalanceSpan, today: IsoDate, firstActivity: IsoDate | null): AccountSpanRange {
  const last = monthOf(today)
  const first = span === 'all' ? monthOf(firstActivity ?? firstDayOf(addMonths(last, -11))) : addMonths(last, 1 - spanMonths[span])
  return { months: monthsBetween(first, last), from: firstDayOf(first), to: today, step: spanSteps[span] }
}

const NO_GAP_NOTICES = new Map<string, string>()

export function heldAccountOf({ account: held, session }: HeldBankAccount): HeldAccount | null {
  const account = accountView(held, NO_GAP_NOTICES)
  if (account === null) return null
  return { account, bank: bankGroupOf(session, [account]) }
}

function amountsByMonth(groups: TransactionGroup[], transfer: boolean) {
  const amounts = new Map<string, { received: DecimalString; spent: DecimalString }>()
  for (const group of groups) {
    if (group.key.transfer !== transfer || group.key.bucket === null) continue
    const key = monthKey(monthOf(group.key.bucket))
    const month = amounts.get(key) ?? { received: ZERO, spent: ZERO }
    amounts.set(key, group.key.direction === 'credit' ? { ...month, received: group.sum.amount } : { ...month, spent: group.sum.amount })
  }
  return amounts
}

function flowChartOf(months: CalendarMonth[], groups: TransactionGroup[], currency: string, transfer: boolean, labels?: FlowLabels): FlowChart | null {
  if (!groups.some((group) => group.key.transfer === transfer)) return null
  const amounts = amountsByMonth(groups, transfer)
  return { columns: months.map((month, index) => monthColumnOf(month, amounts.get(monthKey(month)) ?? { received: ZERO, spent: ZERO }, currency, index === months.length - 1, labels)) }
}

export function moneyInAndOutOf(months: CalendarMonth[], groups: TransactionGroup[], currency: string): FlowChart | null {
  return flowChartOf(months, groups, currency, false)
}

export function movedBetweenAccountsOf(months: CalendarMonth[], groups: TransactionGroup[], currency: string): FlowChart | null {
  return flowChartOf(months, groups, currency, true, transferLabels)
}

export function accountChartsOf(chosen: AccountChart, available: AvailableCharts): AccountCharts {
  const options = accountCharts.filter(({ value }) => value === 'flows' || available[value])
  const first = available.balance ? 'balance' : 'flows'
  return { options, shown: options.some((option) => option.value === chosen) ? chosen : first }
}
