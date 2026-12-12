import type {
  AccountOption,
  Alert,
  NotificationPreferences,
  Bootstrap,
  ApiKey,
  AttentionItem,
  BalanceTrend,
  BankLine,
  TrendStep,
  Bank,
  BankCountry,
  BankingCredential,
  Category,
  MailSecurity,
  MailSettingsView,
  LogoSettingsView,
  DescriptorSettingsView,
  CategoryColor,
  CategorySpending,
  CurrencyHolding,
  LedgerEvent,
  SimilarPayee,
  PayeeSummary,
  PayeeProfile,
  InviteCodeFormat,
  RecurringShow,
  RecurringEntry,
  RecurringView,
  UncategorisedPayee,
  UpcomingBillsResult,
  BucketField,
  IsoDate,
  TransactionGroup,
  Invite,
  MonthlyTotals,
  MonthTotal,
  OAuthGrant,
  CategoryScope,
  RecurringFrequency,
  RecurringPricing,
  RecurringPayment,
  RecurringSeries,
  SetupStatus,
  Scope,
  SyncAvailability,
  SyncHistoryEntry,
  SyncRun,
  HeldAccount,
  Tab,
  TransactionFilter,
  Uuid,
  Viewer,
} from '@/lib/contract/types'

export interface Queries {
  bootstrap: { variables: undefined; result: Bootstrap }
  setupStatus: { variables: undefined; result: SetupStatus }
  viewer: { variables: undefined; result: Viewer | null }
  holdings: { variables: undefined; result: CurrencyHolding[] }
  transactionGroups: { variables: { by: BucketField | null; currency: string; from: IsoDate; to: IsoDate; account?: Uuid }; result: TransactionGroup[] }
  upcomingBills: { variables: undefined; result: UpcomingBillsResult }
  payeeSummary: { variables: { payeeKey: string }; result: PayeeSummary }
  payeeProfile: { variables: { payeeKey: string }; result: PayeeProfile }
  balanceTrend: { variables: { from: IsoDate; to: IsoDate; step: TrendStep; account?: Uuid }; result: BalanceTrend[] }
  activityStart: { variables: undefined; result: IsoDate | null }
  monthlyHistory: { variables: { months: number }; result: MonthlyTotals[] }
  categoryTotals: { variables: { currency: string; from: IsoDate; to: IsoDate }; result: CategorySpending }
  heldAccount: { variables: { accountId: Uuid }; result: HeldAccount | null }
  monthTotals: { variables: { filter: TransactionFilter }; result: MonthTotal[] }
  recurringView: { variables: { show: RecurringShow; search: string }; result: RecurringView }
  recurringSeriesOfEvent: { variables: { eventId: Uuid }; result: RecurringSeries | null }
  recurringSeriesById: { variables: { seriesId: Uuid }; result: RecurringSeries | null }
  alertUnreadCount: { variables: undefined; result: number }
  notificationPreferences: { variables: undefined; result: NotificationPreferences }
  syncAvailability: { variables: { bankSessionId?: Uuid }; result: SyncAvailability }
  banks: { variables: { country: string; search: string }; result: Bank[] }
  bankCountries: { variables: undefined; result: BankCountry[] }
  bankingCredentials: { variables: undefined; result: BankingCredential[] }
  mailSettings: { variables: undefined; result: MailSettingsView | null }
  logoSettings: { variables: undefined; result: LogoSettingsView }
  descriptorSettings: { variables: undefined; result: DescriptorSettingsView }
  inviteCodeFormat: { variables: undefined; result: InviteCodeFormat }
  tab: { variables: { id: Uuid }; result: Tab | null }
  eventTabs: { variables: { eventId: Uuid }; result: Uuid[] }
}

export interface PagedQueries {
  transactions: { variables: { filter: TransactionFilter; take: number; viewedFrom?: Uuid }; item: LedgerEvent; scope: TransactionFilter }
  attention: { variables: undefined; item: AttentionItem }
  uncategorisedPayees: { variables: undefined; item: UncategorisedPayee }
  eventsToCheck: { variables: undefined; item: LedgerEvent }
  similarPayees: { variables: { payeeKey: string; categoryId: Uuid }; item: SimilarPayee }
  payeeSeries: { variables: { payeeKey: string }; item: RecurringSeries }
  recurringEntries: { variables: { show: RecurringShow; search: string }; item: RecurringEntry }
  recurringPayments: { variables: { seriesId: Uuid }; item: RecurringPayment }
  eventRecords: { variables: { eventId: Uuid }; item: BankLine }
  alerts: { variables: undefined; item: Alert }
  syncHistory: { variables: undefined; item: SyncHistoryEntry }
  bankAccounts: { variables: undefined; item: HeldAccount }
  accountOptions: { variables: undefined; item: AccountOption }
  apiKeys: { variables: undefined; item: ApiKey }
  oauthGrants: { variables: undefined; item: OAuthGrant }
  invites: { variables: undefined; item: Invite }
  categories: { variables: undefined; item: Category }
  tabs: { variables: undefined; item: Tab }
  tabTransactions: { variables: { tabId: Uuid }; item: LedgerEvent }
  tabSuggestions: { variables: { tabId: Uuid; from: IsoDate; to: IsoDate }; item: LedgerEvent }
}

export type PagedQueryName = keyof PagedQueries

export type PagedVariables<N extends PagedQueryName> = PagedQueries[N]['variables']

export type PagedItem<N extends PagedQueryName> = PagedQueries[N]['item']

export type StandInScope<N extends PagedQueryName> = PagedQueries[N] extends { scope: infer S } ? S : PagedVariables<N>

export interface Mutations {
  requestSync: { variables: { bankSessionId?: Uuid }; result: SyncRun }
  startBankConnection: { variables: { aspspName: string; aspspCountry: string }; result: { authorizationUrl: string } }
  assignCategory: { variables: { scope: CategoryScope; categoryId: Uuid | null }; result: boolean }
  assignCategoryToPayees: { variables: { payeeKeys: string[]; categoryId: Uuid }; result: boolean }
  assignCategoryToSimilarPayees: { variables: { payeeKey: string; categoryId: Uuid }; result: number }
  resetCategory: { variables: { scope: CategoryScope }; result: boolean }
  mergeRecords: { variables: { recordId: Uuid; otherRecordId: Uuid }; result: boolean }
  splitRecord: { variables: { recordId: Uuid }; result: boolean }
  markMove: { variables: { recordId: Uuid; accountId: Uuid | null; alwaysForPayee: boolean }; result: boolean }
  markNotMove: { variables: { recordId: Uuid }; result: boolean }
  markRefund: { variables: { recordId: Uuid }; result: boolean }
  markIncome: { variables: { recordId: Uuid }; result: boolean }
  samePayee: { variables: { payeeKey: string; sameAs: string }; result: boolean }
  notSamePayee: { variables: { payeeKey: string }; result: boolean }
  markRecurring: { variables: { eventId: Uuid; frequency: RecurringFrequency; pricing: RecurringPricing | null }; result: RecurringSeries }
  dismissRecurring: { variables: { seriesId: Uuid }; result: RecurringSeries }
  markAlertsRead: { variables: undefined; result: boolean }
  dismissAlert: { variables: { alertId: Uuid }; result: boolean }
  updateNotificationPreferences: { variables: { priceAlertEmails: boolean }; result: NotificationPreferences }
  restoreRecurring: { variables: { seriesId: Uuid }; result: RecurringSeries }
  createCategory: { variables: { name: string; color: CategoryColor }; result: Category }
  updateCategory: { variables: { id: Uuid; name?: string; color?: CategoryColor }; result: Category }
  deleteCategory: { variables: { id: Uuid }; result: boolean }
  setBankingCredentials: { variables: { appID: string; privateKeyPem: string }; result: BankingCredential }
  createApiKey: { variables: { name: string; scope: Scope; expiresInDays: number }; result: { apiKey: ApiKey; key: string } }
  revokeApiKey: { variables: { id: Uuid }; result: ApiKey }
  revokeOAuthGrant: { variables: { id: Uuid }; result: OAuthGrant }
  createInvite: { variables: { email: string; expiresInDays: number }; result: { invite: Invite; code: string; emailed: boolean } }
  revokeInvite: { variables: { id: Uuid }; result: Invite }
  setMyEmail: { variables: { email: string }; result: Viewer }
  updateMailSettings: { variables: { host: string; port: number; username: string; password: string | null; fromAddress: string; security: MailSecurity }; result: MailSettingsView }
  sendTestEmail: { variables: undefined; result: boolean }
  setMerchantWebsite: { variables: { merchantKey: string; domain: string | null }; result: boolean }
  updateLogoSettings: { variables: { apiKey: string | null }; result: LogoSettingsView }
  updateDescriptorSettings: { variables: { apiKey: string | null }; result: DescriptorSettingsView }
  changePassword: { variables: { currentPassword: string; newPassword: string }; result: boolean }
  createTab: { variables: { name: string; note: string | null }; result: Tab }
  updateTab: { variables: { id: Uuid; name?: string; note?: string | null }; result: Tab }
  deleteTab: { variables: { id: Uuid }; result: boolean }
  addToTab: { variables: { tabId: Uuid; eventIds: Uuid[] }; result: boolean }
  removeFromTab: { variables: { tabId: Uuid; eventIds: Uuid[] }; result: boolean }
}

export type MutationName = keyof Mutations

export type PlainQueryName = keyof Queries

export { DataError, failureOf, type DataFailure } from '@/lib/golem/failures'
