import type { DecimalString } from '@/lib/contract/types'
import { formatMonth } from '@/lib/dates/format'
import { monthKey, type CalendarMonth } from '@/lib/dates/months'
import { toPlotValue } from '@/lib/money/chartScale'
import { formatMoney } from '@/lib/money/format'
import type { FlowColumn } from '@/ui/FlowBars'

export interface FlowAmounts {
  received: DecimalString
  spent: DecimalString
}

export interface FlowLabels {
  received: string
  spent: string
}

const spendingLabels: FlowLabels = { received: 'Received', spent: 'Spent' }

interface FlowColumnInput {
  key: string
  label: string
  title: string
  amounts: FlowAmounts
  currency: string
  active: boolean
  labels?: FlowLabels
}

export function barHeightOf(amount: DecimalString) {
  return Math.max(0, toPlotValue(amount))
}

export function flowColumnOf({ key, label, title, amounts, currency, active, labels = spendingLabels }: FlowColumnInput): FlowColumn {
  return {
    key,
    label,
    inflow: barHeightOf(amounts.received),
    outflow: barHeightOf(amounts.spent),
    active,
    tip: {
      title,
      rows: [
        { label: labels.received, value: formatMoney(amounts.received, currency) },
        { label: labels.spent, value: formatMoney(amounts.spent, currency) },
      ],
    },
  }
}

export function monthColumnOf(month: CalendarMonth, amounts: FlowAmounts, currency: string, active = false, labels?: FlowLabels): FlowColumn {
  return flowColumnOf({ key: monthKey(month), label: formatMonth(month.year, month.month, true), title: `${formatMonth(month.year, month.month)} ${month.year}`, amounts, currency, active, labels })
}
