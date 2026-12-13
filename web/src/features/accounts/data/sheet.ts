import type { DecimalString, HeldAccount as HeldBankAccount, IsoDate, TransactionGroup, TrendStep } from '@/lib/contract/types'
import { addMonths, firstDayOf, monthKey, monthOf, monthsBetween, type CalendarMonth } from '@/lib/dates/months'
import { monthColumnOf, type FlowAmounts } from '@/lib/charts/flowColumns'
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
  hasMoves: boolean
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
]

export interface AvailableCharts {
  balance: boolean
}

const spanMonths: Record<Exclude<BalanceSpan, 'all'>, number> = { '3m': 3, '6m': 6, '12m': 12 }

const spanSteps: Record<BalanceSpan, TrendStep> = { '3m': 'day', '6m': 'week', '12m': 'week', all: 'month' }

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

interface MonthAmounts {
  money: FlowAmounts
  moved: FlowAmounts
}

const NO_AMOUNTS: FlowAmounts = { received: ZERO, spent: ZERO }

function amountsByMonth(groups: TransactionGroup[]) {
  const amounts = new Map<string, MonthAmounts>()
  for (const group of groups) {
    if (group.key.bucket === null) continue
    const key = monthKey(monthOf(group.key.bucket))
    const month = amounts.get(key) ?? { money: NO_AMOUNTS, moved: NO_AMOUNTS }
    const side = group.key.transfer ? 'moved' : 'money'
    const field = group.key.direction === 'credit' ? 'received' : 'spent'
    amounts.set(key, { ...month, [side]: { ...month[side], [field]: group.sum.amount } })
  }
  return amounts
}

export function moneyInAndOutOf(months: CalendarMonth[], groups: TransactionGroup[], currency: string): FlowChart | null {
  if (groups.length === 0) return null
  const amounts = amountsByMonth(groups)
  const hasMoves = groups.some((group) => group.key.transfer)
  const columns = months.map((month, index) => {
    const { money, moved } = amounts.get(monthKey(month)) ?? { money: NO_AMOUNTS, moved: NO_AMOUNTS }
    return monthColumnOf(month, money, currency, index === months.length - 1, undefined, hasMoves ? moved : undefined)
  })
  return { columns, hasMoves }
}

export function accountChartsOf(chosen: AccountChart, available: AvailableCharts): AccountCharts {
  const options = accountCharts.filter(({ value }) => value === 'flows' || available.balance)
  const first = available.balance ? 'balance' : 'flows'
  return { options, shown: options.some((option) => option.value === chosen) ? chosen : first }
}
