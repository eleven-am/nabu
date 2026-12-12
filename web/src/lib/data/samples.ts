import { rangeOf } from '@/features/overview/data/flow'
import type { DecimalString, IsoDate, Uuid } from '@/lib/contract/types'
import type { PagedQueryName, PagedVariables, PlainQueryName, Queries } from './operations'

export type QuerySamples = { [N in PlainQueryName]: Queries[N]['variables'][] }
export type PageSamples = { [N in PagedQueryName]: PagedVariables<N>[] }

const anyUuid = '00000000-0000-4000-8000-000000000001' as Uuid
const frameRanges = (['month', 'year'] as const).map((frame) => rangeOf(frame, Date.now()))
const currencies = ['EUR', 'GBP']
const trendSteps = ['day', 'week', 'month'] as const

const recurringShows = [
  { show: 'all', search: '' },
  { show: 'due', search: '' },
  { show: 'maybe', search: 'sweep' },
] as const

export const querySamples: QuerySamples = {
  bootstrap: [undefined],
  setupStatus: [undefined],
  viewer: [undefined],
  holdings: [undefined],
  transactionGroups: [
    ...currencies.flatMap((currency) =>
      frameRanges.flatMap((range) => [
        { by: range.by, currency, from: range.from, to: range.to },
        { by: null, currency, from: range.from, to: range.to },
      ]),
    ),
    { by: 'bookingMonth', currency: 'EUR', from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate },
    { by: 'bookingMonth', currency: 'EUR', from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate, account: anyUuid },
  ],
  monthTotals: [{ filter: {} }, { filter: { direction: 'debit', text: 'lidl', from: '2026-01-01' as IsoDate } }],
  upcomingBills: [undefined],
  payeeSummary: [{ payeeKey: 'sweepmerchant' }],
  payeeProfile: [{ payeeKey: 'sweepmerchant' }],
  balanceTrend: [...trendSteps.map((step) => ({ from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate, step })), { from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate, step: 'month', account: anyUuid }],
  activityStart: [undefined],
  monthlyHistory: [{ months: 12 }, { months: 1 }],
  categoryTotals: [{ currency: 'EUR', from: '2020-01-01' as IsoDate, to: '2026-12-31' as IsoDate }],
  heldAccount: [{ accountId: anyUuid }],
  recurringView: [...recurringShows],
  recurringSeriesOfEvent: [{ eventId: anyUuid }],
  recurringSeriesById: [{ seriesId: anyUuid }],
  alertUnreadCount: [undefined],
  notificationPreferences: [undefined],
  syncAvailability: [{}, { bankSessionId: anyUuid }],
  banks: [
    { country: 'GB', search: '' },
    { country: 'FI', search: 'nordea' },
  ],
  bankCountries: [undefined],
  bankingCredentials: [undefined],
  mailSettings: [undefined],
  logoSettings: [undefined],
  descriptorSettings: [undefined],
  inviteCodeFormat: [undefined],
  tab: [{ id: anyUuid }],
  eventTabs: [{ eventId: anyUuid }],
}

export const pageSamples: PageSamples = {
  transactions: [
  { filter: {}, take: 5 },
  { filter: { accountID: anyUuid }, take: 5 },
  { filter: { direction: 'credit' }, take: 5 },
  { filter: { direction: 'debit', from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate }, take: 5 },
  { filter: { min: '1' as DecimalString, max: '500.5' as DecimalString }, take: 5 },
  { filter: { text: 'a' }, take: 5 },
  { filter: { category: 'none' }, take: 5 },
  { filter: { category: anyUuid }, take: 5 },
  { filter: { event: anyUuid }, take: 1 },
  { filter: { accountID: anyUuid, direction: 'debit', from: '2026-01-01' as IsoDate, to: '2026-12-31' as IsoDate, min: '1' as DecimalString, max: '500' as DecimalString, text: 'shop', category: 'none' }, take: 60 },
],
  attention: [undefined],
  uncategorisedPayees: [undefined],
  eventsToCheck: [undefined],
  similarPayees: [{ payeeKey: 'sweepmerchant', categoryId: anyUuid }],
  payeeSeries: [{ payeeKey: 'sweepmerchant' }],
  recurringEntries: [...recurringShows],
  recurringPayments: [{ seriesId: anyUuid }],
  eventRecords: [{ eventId: anyUuid }],
  alerts: [undefined],
  syncHistory: [undefined],
  bankAccounts: [undefined],
  accountOptions: [undefined],
  apiKeys: [undefined],
  oauthGrants: [undefined],
  invites: [undefined],
  categories: [undefined],
  tabs: [undefined],
  tabTransactions: [{ tabId: anyUuid }],
  tabSuggestions: [{ tabId: anyUuid, from: '2026-11-28' as IsoDate, to: '2026-12-05' as IsoDate }],
}

export const adminOnlyQueries: readonly (PlainQueryName | PagedQueryName)[] = ['bankingCredentials', 'mailSettings', 'logoSettings', 'descriptorSettings', 'invites']
