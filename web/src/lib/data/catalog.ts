import * as documents from './documents'
import { earliestOf, firstBankStateChange, turnsOverAtLocalMidnight } from './freshness'
import { ACCOUNT_PAGE_SIZE, LIST_PAGE_SIZE } from './limits'
import {
  accountOptionsOf,
  alertOf,
  bankAccountsOf,
  bankLinesOf,
  apiKeyOf,
  attentionOf,
  balanceTrendOf,
  categorySpendingOf,
  availabilityOf,
  bankCountriesOf,
  heldAccountByIdOf,
  bankingCredentialOf,
  categoryOf,
  grantOf,
  holdingsOf,
  setupOf,
  inviteOf,
  mailSettingsOf,
  monthlyHistoryOf,
  recurringOf,
  recurringPaymentOf,
  required,
  syncHistoryOf,
  syncRunOf,
  tabOf,
  upcomingBillsOf,
  uncategorisedPayeesOf,
  similarPayeesOf,
  payeeSummaryOf,
  payeeProfileOf,
  recurringViewOf,
  recurringEntriesOf,
  feedVariablesOf,
  flowGroupOf,
  filterVariablesOf,
  monthTotalOf,
  eventOf,
  viewerOf,
} from './mappers'
import type { MutationName, Mutations, PagedItem, PagedQueryName, PagedVariables, PlainQueryName, Queries, StandInScope } from './operations'
import type { SyncAvailabilityState } from '@/lib/contract/types'
import { graphqlMutation, pagedSpec, plan, type GolemQuerySpec, type MutationSpec, type PagedQuerySpec, type QueryPlan } from './plan'

export type QuerySpecs = {
  [N in PlainQueryName]: GolemQuerySpec<Queries[N]['variables'], Queries[N]['result']>
}
export type PagedQuerySpecs = {
  [N in PagedQueryName]: PagedQuerySpec<PagedVariables<N>, PagedItem<N>, StandInScope<N>>
}
export type MutationSpecs = { [N in MutationName]: MutationSpec<Mutations[N]['variables'], Mutations[N]['result']> }

const flowBuckets = { bookingDate: 'day', bookingWeek: 'week', bookingMonth: 'month' } as const

function transactionGroupPlan({ by, currency, from, to, account }: Queries['transactionGroups']['variables']): QueryPlan<Queries['transactionGroups']['result']> {
  return plan(documents.FLOW_TOTALS, { by: by === null ? 'none' : flowBuckets[by], currency, from, to, account }, (data) => data.flowTotals.map(flowGroupOf))
}

const waitsUntilAvailable: ReadonlySet<SyncAvailabilityState> = new Set(['cooldown', 'daily_limit_reached'])

export const pagedQuerySpecs: PagedQuerySpecs = {
  transactions: {
    transport: 'continuation',
    plan: ({ filter, take, viewedFrom }) => plan(documents.TRANSACTION_FEED, feedVariablesOf(filter, take, viewedFrom), (data) => data.transactionFeed.items.map(eventOf)),
    standInScopeOf: ({ filter }) => filter,
  },
  attention: pagedSpec('continuation', () => plan(documents.ATTENTION, {}, attentionOf), turnsOverAtLocalMidnight),
  uncategorisedPayees: pagedSpec('continuation', () => plan(documents.UNCATEGORISED_PAYEES, {}, uncategorisedPayeesOf)),
  eventsToCheck: pagedSpec('continuation', () => plan(documents.EVENTS_TO_CHECK, {}, (data) => data.eventsToCheck.items.map(eventOf))),
  similarPayees: pagedSpec('continuation', ({ payeeKey, categoryId }) => plan(documents.SIMILAR_PAYEES, { payeeKey, categoryId }, similarPayeesOf)),
  payeeSeries: pagedSpec('continuation', ({ payeeKey }) => plan(documents.PAYEE_SERIES, { payeeKey }, (data) => data.recurringList.items.map(recurringOf)), turnsOverAtLocalMidnight),
  recurringEntries: pagedSpec(
    'continuation',
    ({ show, search }) => plan(documents.RECURRING_ENTRIES, { show, search: search === '' ? null : search }, recurringEntriesOf),
    turnsOverAtLocalMidnight,
  ),
  recurringPayments: pagedSpec('continuation', ({ seriesId }) => plan(documents.RECURRING_PAYMENTS, { seriesId }, (data) => data.recurringPayments.items.map(recurringPaymentOf))),
  eventRecords: pagedSpec('continuation', ({ eventId }) => plan(documents.EVENT_RECORDS, { eventId }, bankLinesOf)),
  alerts: pagedSpec('continuation', () => plan(documents.ALERTS, {}, (data) => data.alerts.items.map(alertOf))),
  syncHistory: pagedSpec('continuation', () => plan(documents.SYNC_HISTORY, {}, syncHistoryOf)),
  bankAccounts: pagedSpec('infinite', () => plan(documents.BANK_ACCOUNTS, { take: ACCOUNT_PAGE_SIZE }, bankAccountsOf), firstBankStateChange),
  accountOptions: pagedSpec('infinite', () => plan(documents.ACCOUNT_OPTIONS, { take: LIST_PAGE_SIZE }, accountOptionsOf)),
  apiKeys: pagedSpec('continuation', () => plan(documents.API_KEYS, {}, (data) => data.activeApiKeys.items.map(apiKeyOf))),
  oauthGrants: pagedSpec('continuation', () => plan(documents.OAUTH_GRANTS, {}, (data) => data.activeOAuthGrants.items.map(grantOf))),
  invites: pagedSpec('continuation', () => plan(documents.INVITES, {}, (data) => data.openInvites.items.map(inviteOf)), (invites) => earliestOf(invites.map((invite) => invite.expiresAt))),
  categories: pagedSpec('infinite', () => plan(documents.CATEGORIES, {}, (data) => data.categories.map(categoryOf))),
  tabs: pagedSpec('continuation', () => plan(documents.TABS, {}, (data) => data.tabs.items.map(tabOf))),
  tabTransactions: pagedSpec('continuation', ({ tabId }) => plan(documents.TAB_TRANSACTIONS, { tabId }, (data) => data.tabTransactions.items.map(eventOf))),
  tabSuggestions: pagedSpec('continuation', ({ tabId, from, to }) => plan(documents.TAB_SUGGESTIONS, { tabId, from, to }, (data) => data.tabSuggestions.items.map(eventOf))),
}

export const querySpecs: QuerySpecs = {
  bootstrap: { transport: 'static', plan: () => plan(documents.BOOTSTRAP, {}, (data) => ({ setup: setupOf(data.setupStatus), viewer: viewerOf(data.viewer) })) },
  setupStatus: { transport: 'static', plan: () => plan(documents.SETUP_STATUS, {}, (data) => setupOf(data.setupStatus)) },
  viewer: { transport: 'static', plan: () => plan(documents.VIEWER, {}, (data) => viewerOf(data.viewer)) },
  holdings: { transport: 'live', plan: () => plan(documents.HOLDINGS, {}, holdingsOf), expiresAt: turnsOverAtLocalMidnight },
  transactionGroups: { transport: 'live', plan: transactionGroupPlan, standsInWhileUnchanged: ['currency'] },
  monthTotals: { transport: 'live', plan: ({ filter }) => plan(documents.MONTH_TOTALS, filterVariablesOf(filter), (data) => data.monthTotals.map(monthTotalOf)) },
  upcomingBills: { transport: 'live', plan: () => plan(documents.UPCOMING_BILLS, {}, upcomingBillsOf), expiresAt: turnsOverAtLocalMidnight },
  payeeSummary: {
    transport: 'live',
    plan: ({ payeeKey }) => plan(documents.PAYEE_SUMMARY, { payeeKey }, payeeSummaryOf),
    expiresAt: turnsOverAtLocalMidnight,
  },
  payeeProfile: { transport: 'live', plan: ({ payeeKey }) => plan(documents.PAYEE_PROFILE, { payeeKey }, payeeProfileOf) },
  heldAccount: { transport: 'live', plan: ({ accountId }) => plan(documents.ACCOUNT_BY_ID, { accountId }, heldAccountByIdOf), expiresAt: (held) => (held === null ? null : firstBankStateChange([held])) },
  balanceTrend: { transport: 'live', plan: ({ from, to, step, account }) => plan(documents.BALANCE_TREND, { from, to, step, account }, balanceTrendOf), standsInWhileUnchanged: [] },
  recurringView: {
    transport: 'live',
    plan: ({ show, search }) => plan(documents.RECURRING_VIEW, { show, search: search === '' ? null : search }, recurringViewOf),
    expiresAt: turnsOverAtLocalMidnight,
    standsInWhileUnchanged: [],
  },
  recurringSeriesOfEvent: {
    transport: 'live',
    plan: ({ eventId }) => plan(documents.RECURRING_SERIES_OF_EVENT, { eventId }, (data) => (data.recurringSeriesOfEvent ? recurringOf(data.recurringSeriesOfEvent) : null)),
    expiresAt: turnsOverAtLocalMidnight,
  },
  recurringSeriesById: {
    transport: 'live',
    plan: ({ seriesId }) => plan(documents.RECURRING_SERIES_BY_ID, { seriesId }, (data) => data.recurringList.items.map(recurringOf)[0] ?? null),
    expiresAt: turnsOverAtLocalMidnight,
  },
  alertUnreadCount: { transport: 'live', plan: () => plan(documents.ALERT_UNREAD_COUNT, {}, (data) => data.alertUnreadCount) },
  notificationPreferences: { transport: 'static', plan: () => plan(documents.NOTIFICATION_PREFERENCES, {}, (data) => data.notificationPreferences) },
  syncAvailability: {
    transport: 'live',
    plan: ({ bankSessionId }) => plan(documents.SYNC_AVAILABILITY, { bankSessionId }, availabilityOf),
    expiresAt: (availability) => (waitsUntilAvailable.has(availability.state) && availability.availableAt !== null ? Date.parse(availability.availableAt) : null),
  },
  banks: {
    transport: 'static',
    plan: ({ country, search }) => plan(documents.BANKS, { country, search: search === '' ? null : search }, (data) => data.banks.map((bank) => ({ ...bank, logo: null }))),
    standsInWhileUnchanged: ['country'],
  },
  bankCountries: { transport: 'static', plan: () => plan(documents.BANK_COUNTRIES, {}, bankCountriesOf) },
  bankingCredentials: { transport: 'live', plan: () => plan(documents.BANKING_CREDENTIALS, {}, (data) => data.bankingCredentials.map(bankingCredentialOf)) },
  mailSettings: { transport: 'static', plan: () => plan(documents.MAIL_SETTINGS, {}, (data) => mailSettingsOf(data.mailSettings)) },
  logoSettings: { transport: 'static', plan: () => plan(documents.LOGO_SETTINGS, {}, (data) => data.logoSettings) },
  descriptorSettings: { transport: 'static', plan: () => plan(documents.DESCRIPTOR_SETTINGS, {}, (data) => data.descriptorSettings) },
  activityStart: { transport: 'live', plan: () => plan(documents.ACTIVITY_START, {}, (data) => data.activityStart.month) },
  monthlyHistory: { transport: 'live', plan: ({ months }) => plan(documents.MONTHLY_HISTORY, { months }, monthlyHistoryOf), expiresAt: turnsOverAtLocalMidnight },
  categoryTotals: { transport: 'live', plan: ({ currency, from, to }) => plan(documents.CATEGORY_TOTALS, { currency, from, to }, categorySpendingOf), standsInWhileUnchanged: ['currency'] },
  inviteCodeFormat: { transport: 'static', audience: 'anyone', plan: () => plan(documents.INVITE_CODE_FORMAT, {}, (data) => data.inviteCodeFormat) },
  tab: { transport: 'live', plan: ({ id }) => plan(documents.TAB, { id }, (data) => (data.tab ? tabOf(data.tab) : null)) },
  eventTabs: { transport: 'live', plan: ({ eventId }) => plan(documents.EVENT_TABS, { eventId }, (data) => data.eventTabs) },
}

export const mutationSpecs: MutationSpecs = {
  requestSync: graphqlMutation(documents.REQUEST_SYNC, { variables: ({ bankSessionId }) => ({ bankSessionId }), map: (data) => syncRunOf(data.requestSync) }),
  startBankConnection: graphqlMutation(documents.START_BANK_CONNECTION, {
    variables: ({ aspspName, aspspCountry }) => ({ aspspName, country: aspspCountry }),
    map: (data) => data.startBankConnection,
  }),
  assignCategory: graphqlMutation(documents.ASSIGN_CATEGORY, { variables: ({ scope, categoryId }) => ({ scope, categoryId }), map: (data) => data.assignCategory }),
  assignCategoryToPayees: graphqlMutation(documents.ASSIGN_CATEGORY_TO_PAYEES, { variables: ({ payeeKeys, categoryId }) => ({ payeeKeys, categoryId }), map: (data) => data.assignCategoryToPayees }),
  assignCategoryToSimilarPayees: graphqlMutation(documents.ASSIGN_CATEGORY_TO_SIMILAR_PAYEES, { variables: ({ payeeKey, categoryId }) => ({ payeeKey, categoryId }), map: (data) => data.assignCategoryToSimilarPayees }),
  resetCategory: graphqlMutation(documents.RESET_CATEGORY, { variables: ({ scope }) => ({ scope }), map: (data) => data.resetCategory }),
  mergeRecords: graphqlMutation(documents.MERGE_RECORDS, { variables: (variables) => variables, map: (data) => data.mergeRecords }),
  splitRecord: graphqlMutation(documents.SPLIT_RECORD, { variables: (variables) => variables, map: (data) => data.splitRecord }),
  markMove: graphqlMutation(documents.MARK_MOVE, { variables: (variables) => variables, map: (data) => data.markMove }),
  markNotMove: graphqlMutation(documents.MARK_NOT_MOVE, { variables: (variables) => variables, map: (data) => data.markNotMove }),
  markRefund: graphqlMutation(documents.MARK_REFUND, { variables: (variables) => variables, map: (data) => data.markRefund }),
  markIncome: graphqlMutation(documents.MARK_INCOME, { variables: (variables) => variables, map: (data) => data.markIncome }),
  samePayee: graphqlMutation(documents.SAME_PAYEE, { variables: (variables) => variables, map: (data) => data.samePayee }),
  notSamePayee: graphqlMutation(documents.NOT_SAME_PAYEE, { variables: (variables) => variables, map: (data) => data.notSamePayee }),
  markRecurring: graphqlMutation(documents.MARK_RECURRING, { variables: (variables) => variables, map: (data) => recurringOf(data.markRecurring) }),
  dismissRecurring: graphqlMutation(documents.DISMISS_RECURRING, { variables: (variables) => variables, map: (data) => recurringOf(data.dismissRecurring) }),
  restoreRecurring: graphqlMutation(documents.RESTORE_RECURRING, { variables: (variables) => variables, map: (data) => recurringOf(data.restoreRecurring) }),
  markAlertsRead: graphqlMutation(documents.MARK_ALERTS_READ, { variables: () => ({}), map: (data) => data.markAlertsRead }),
  dismissAlert: graphqlMutation(documents.DISMISS_ALERT, { variables: (variables) => variables, map: (data) => data.dismissAlert }),
  updateNotificationPreferences: graphqlMutation(documents.UPDATE_NOTIFICATION_PREFERENCES, { variables: (variables) => variables, map: (data) => data.updateNotificationPreferences }),
  createCategory: graphqlMutation(documents.CREATE_CATEGORY, { variables: (variables) => variables, map: (data) => categoryOf(data.createCategory) }),
  updateCategory: graphqlMutation(documents.UPDATE_CATEGORY, { variables: (variables) => variables, map: (data) => categoryOf(data.updateCategory) }),
  deleteCategory: graphqlMutation(documents.DELETE_CATEGORY, { variables: (variables) => variables, map: (data) => data.deleteCategory }),
  setBankingCredentials: graphqlMutation(documents.SET_BANKING_CREDENTIALS, {
    variables: ({ appID, privateKeyPem }) => ({ appId: appID, privateKeyPem }),
    map: (data) => bankingCredentialOf(data.setBankingCredentials),
  }),
  createApiKey: graphqlMutation(documents.CREATE_API_KEY, {
    variables: (variables) => variables,
    map: (data) => ({ apiKey: apiKeyOf(data.createApiKey.apiKey), key: data.createApiKey.key }),
  }),
  revokeApiKey: graphqlMutation(documents.REVOKE_API_KEY, { variables: (variables) => variables, map: (data) => apiKeyOf(data.revokeApiKey) }),
  revokeOAuthGrant: graphqlMutation(documents.REVOKE_OAUTH_GRANT, { variables: (variables) => variables, map: (data) => grantOf(data.revokeOAuthGrant) }),
  createInvite: graphqlMutation(documents.CREATE_INVITE, {
    variables: (variables) => variables,
    map: (data) => ({ invite: inviteOf(data.createInvite.invite), code: data.createInvite.code, emailed: data.createInvite.emailed }),
  }),
  revokeInvite: graphqlMutation(documents.REVOKE_INVITE, { variables: (variables) => variables, map: (data) => inviteOf(data.revokeInvite) }),
  setMyEmail: graphqlMutation(documents.SET_MY_EMAIL, { variables: (variables) => variables, map: (data) => required(viewerOf(data.setMyEmail)) }),
  updateMailSettings: graphqlMutation(documents.UPDATE_MAIL_SETTINGS, { variables: (variables) => variables, map: (data) => required(mailSettingsOf(data.updateMailSettings)) }),
  sendTestEmail: graphqlMutation(documents.SEND_TEST_EMAIL, { variables: () => ({}), map: (data) => data.sendTestEmail }),
  setMerchantWebsite: graphqlMutation(documents.SET_MERCHANT_WEBSITE, { variables: (variables) => variables, map: (data) => data.setMerchantWebsite }),
  updateLogoSettings: graphqlMutation(documents.UPDATE_LOGO_SETTINGS, { variables: (variables) => variables, map: (data) => data.updateLogoSettings }),
  updateDescriptorSettings: graphqlMutation(documents.UPDATE_DESCRIPTOR_SETTINGS, { variables: (variables) => variables, map: (data) => data.updateDescriptorSettings }),
  changePassword: graphqlMutation(documents.CHANGE_PASSWORD, { variables: (variables) => variables, map: (data) => data.changePassword }),
  createTab: graphqlMutation(documents.CREATE_TAB, { variables: (variables) => variables, map: (data) => tabOf(data.createTab) }),
  updateTab: graphqlMutation(documents.UPDATE_TAB, { variables: (variables) => variables, map: (data) => tabOf(data.updateTab) }),
  deleteTab: graphqlMutation(documents.DELETE_TAB, { variables: (variables) => variables, map: (data) => data.deleteTab }),
  addToTab: graphqlMutation(documents.ADD_TO_TAB, { variables: (variables) => variables, map: (data) => data.addToTab }),
  removeFromTab: graphqlMutation(documents.REMOVE_FROM_TAB, { variables: (variables) => variables, map: (data) => data.removeFromTab }),
}
