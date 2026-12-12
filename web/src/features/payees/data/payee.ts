import type { DecimalString, IsoDate, LedgerEvent, MonthTotal, PayeeCurrencyFlow, PayeeFlow, PayeeProfile, PayeeSummary, RecurringSeries, Uuid } from '@/lib/contract/types'
import { formatDay } from '@/lib/dates/format'
import { monthKey, monthOf } from '@/lib/dates/months'
import { monthColumnOf } from '@/lib/charts/flowColumns'
import { labelOf, type CategoryLabel } from '@/features/categories/catalogue'
import { groupByMonth, toRow, type MonthGroupView, type TransactionRowView } from '@/features/transactions/data/mappers'
import { seriesDetailOf, type SeriesView } from '@/features/recurring/data/mappers'
import type { FlowColumn } from '@/ui/FlowBars'

const ZERO = '0' as DecimalString

export type PayeeStanding = 'Due' | 'Maybe' | 'Ended' | 'Hidden'

export interface PayeeSeriesView {
  series: SeriesView
  standing: PayeeStanding
}

export type PayeeTotals = Omit<PayeeCurrencyFlow, 'count'>

export interface PayeeAlias {
  payeeKey: string
  name: string
}

export interface PayeeChart {
  currency: string
  columns: FlowColumn[]
}

export interface PayeeStats {
  totals: PayeeTotals[]
  leading: PayeeFlow
  paidAny: boolean
  receivedAny: boolean
  count: number
  span: string
  chart: PayeeChart
}

export interface PayeeView {
  payeeKey: string
  name: string
  logoUrl: string | null
  website: string | null
  category: CategoryLabel
  categoryId: Uuid | null
  stats: PayeeStats | null
  series: PayeeSeriesView[]
  newest: TransactionRowView
  months: MonthGroupView[]
  aliases: PayeeAlias[]
  ownAccount: boolean
}

export interface PayeeInputs {
  payeeKey: string
  events: LedgerEvent[]
  summary: PayeeSummary
  profile: PayeeProfile
  series: RecurringSeries[]
  today: IsoDate
  totals: MonthTotal[] | null
}

function chartOf(summary: PayeeSummary, currency: string): PayeeChart {
  const flows = new Map(summary.months.filter((flow) => flow.currency === currency).map((flow) => [flow.month.slice(0, 7), flow]))
  const months = summary.chartMonths.map(monthOf)
  const columns = months.map((month, index) => {
    const flow = flows.get(monthKey(month))
    return monthColumnOf(month, { received: flow?.received ?? ZERO, spent: flow?.paid ?? ZERO }, currency, index === months.length - 1)
  })
  return { currency, columns }
}

function statsOf(summary: PayeeSummary, profile: PayeeProfile): PayeeStats | null {
  const currencies = [...summary.currencies].sort((a, b) => b.count - a.count)
  const [main] = currencies
  if (!main || !summary.span || !profile.stats) return null
  return {
    totals: currencies.map(({ currency, paid, received, paidThisYear, receivedThisYear }) => ({ currency, paid, received, paidThisYear, receivedThisYear })),
    leading: profile.stats.leading,
    paidAny: profile.stats.paidAny,
    receivedAny: profile.stats.receivedAny,
    count: summary.span.count,
    span: `${formatDay(summary.span.first, true)} – ${formatDay(summary.span.last, true)}`,
    chart: chartOf(summary, main.currency),
  }
}

function standingOf(series: SeriesView): PayeeStanding {
  if (series.hidden) return 'Hidden'
  if (series.standing === 'late') return 'Maybe'
  if (series.standing === 'ended') return 'Ended'
  return 'Due'
}

const standingOrder: Record<PayeeStanding, number> = { Due: 0, Maybe: 1, Ended: 2, Hidden: 3 }

function seriesOf(series: RecurringSeries[], today: IsoDate): PayeeSeriesView[] {
  return series
    .map((entry) => {
      const view = seriesDetailOf(entry, today)
      return { series: view, standing: standingOf(view) }
    })
    .sort((a, b) => standingOrder[a.standing] - standingOrder[b.standing])
}

export function payeeViewOf({ payeeKey, events, summary, profile, series, today, totals }: PayeeInputs): PayeeView | null {
  const newest = events[0]
  if (!newest) return null
  const logo = events.find((event) => event.logo !== null)?.logo ?? null
  const { category } = profile
  return {
    payeeKey,
    name: newest.payeeName,
    logoUrl: logo?.url ?? null,
    website: logo?.website ?? null,
    category: labelOf(category),
    categoryId: category?.id ?? null,
    stats: statsOf(summary, profile),
    series: seriesOf(series, today),
    newest: toRow(newest),
    months: groupByMonth({ events, today, totals }),
    aliases: profile.aliases.map((alias) => ({ payeeKey: alias.payeeKey, name: alias.name })),
    ownAccount: profile.ownAccount,
  }
}
