export type DecimalString = string & { readonly __brand: 'DecimalString' }
export type IsoDate = string & { readonly __brand: 'IsoDate' }
export type IsoDateTime = string & { readonly __brand: 'IsoDateTime' }
export type Uuid = string & { readonly __brand: 'Uuid' }

export const categoryColors = [
  'olive',
  'amber',
  'slate',
  'umber',
  'pewter',
  'lavender',
  'terracotta',
  'ochre',
  'eucalyptus',
  'dusk',
  'lagoon',
  'mulberry',
  'moss',
  'stone',
  'sand',
  'oxblood',
  'ink',
  'forest',
  'ash',
  'cobalt',
  'rose',
] as const

export type CategoryColor = (typeof categoryColors)[number]

export interface Category {
  id: Uuid
  name: string
  color: CategoryColor
  builtinKey: string | null
}
export type Direction = 'credit' | 'debit'
export type Role = 'admin' | 'member'
export type Scope = 'read' | 'read_write'
export type ConnectionState = 'active' | 'expiring' | 'expired' | 'revoked'
export type SyncTrigger = 'connection' | 'manual' | 'scheduled'
export type SyncStatus = 'queued' | 'running' | 'succeeded' | 'partial' | 'failed'
export type AttentionKind =
  | 'consent_expiring'
  | 'consent_expired'
  | 'consent_revoked'
  | 'sync_failed'
  | 'sync_partial'
  | 'account_currency_unusable'
  | 'balance_gap'
export type SyncAvailabilityState = 'available' | 'cooldown' | 'daily_limit_reached' | 'no_credentials' | 'no_active_session' | 'read_only'
export type OAuthClientKind = 'dynamic' | 'metadata_document'

export interface Viewer {
  id: Uuid | null
  username: string | null
  role: Role | null
  email: string | null
}

export type MailSecurity = 'starttls' | 'tls' | 'none'

export interface MailSettingsView {
  host: string
  port: number
  username: string
  fromAddress: string
  security: MailSecurity
  passwordSet: boolean
  updatedAt: IsoDateTime
}

export interface Balance {
  id: Uuid | null
  accountID: Uuid | null
  balanceType: string | null
  asOf: IsoDate | null
  amount: DecimalString | null
  currency: string | null
}

export interface Account {
  id: Uuid | null
  bankSessionID: Uuid | null
  iban: string | null
  displayName: string
  ibanTail: string
  currency: string | null
  accountType: string | null
  balanceIsFiller: boolean
  currentBalance: Balance | null
  balanceHistory: Balance[]
}

export interface AccountOption {
  id: Uuid
  name: string
}

export interface HeldAccount {
  account: Account
  session: BankSession
}

export interface BankSession {
  id: Uuid | null
  aspspName: string | null
  aspspCountry: string | null
  state: ConnectionState
  isCurrent: boolean
  currentSessionId: Uuid
  validUntil: IsoDateTime | null
  createdAt: IsoDateTime | null
  bankState: ConnectionState
  bankValidUntil: IsoDateTime
  bankStateChanges: IsoDateTime[]
}

export type EventKind = 'purchase' | 'income' | 'refund' | 'move'

export type MoveKind = 'none' | 'transfer' | 'cardBill' | 'topUp' | 'exchange' | 'returnedDebit'

export type GroupReason = 'correction' | 'sameBankId' | 'cardCopy' | 'mirroredMove' | 'exchange' | 'returnedDebit' | 'oneSidedMove' | 'moneyBack' | 'otherMoneyIn' | 'otherMoneyOut'

export type EventDoubt = 'none' | 'possibleDuplicate' | 'possibleMove' | 'otherSideUnknown' | 'billOrRefund'

export type AliasSource = 'none' | 'website' | 'user'

export interface BankLine {
  id: Uuid
  accountID: Uuid
  accountName: string
  date: IsoDate
  amount: DecimalString
  currency: string
  direction: Direction
  text: string
}

export interface PayeeMerge {
  payeeKey: string
  name: string
  source: AliasSource
}

export interface LedgerEvent {
  id: Uuid
  kind: EventKind
  moveKind: MoveKind
  date: IsoDate
  amount: DecimalString
  currency: string
  direction: Direction
  shownDirection: Direction | null
  accountID: Uuid
  accountName: string
  faceRecordID: Uuid
  counterAccountID: Uuid | null
  counterAccountName: string | null
  counterLabel: string
  counterAmount: DecimalString | null
  counterCurrency: string | null
  payeeKey: string
  payeeName: string
  payeeMerge: PayeeMerge | null
  description: string
  category: Category | null
  categoryReason: CategoryReason
  groupedBy: GroupReason
  doubt: EventDoubt
  pending: boolean
  logo: EventLogo | null
  recurringOffer: RecurringOffer
  lineCount: number
}

export interface RecurringOffer {
  canMark: boolean
  trackSeparately: RecurringFrequency | null
}

export interface MonthlyTotalsEntry {
  currency: string
  direction: Direction
  total: DecimalString
  count: number
}

export interface CategoryTotal {
  currency: string
  category: Category | null
  total: DecimalString
  count: number
}

export interface CategorySpending {
  categories: CategoryTotal[]
  coverage: number | null
}

export interface MonthTotal {
  month: IsoDate
  currency: string
  spent: DecimalString | null
  received: DecimalString | null
}

export interface MonthlyTotals {
  year: number
  month: number
  entries: MonthlyTotalsEntry[]
}

export type FlowPeriod = 'this_month' | 'three_months' | 'six_months' | 'year_to_date' | 'twelve_months'
export type BucketField = 'bookingDate' | 'bookingWeek' | 'bookingMonth'

export interface TransactionGroup {
  key: { bucket: IsoDate | null; direction: Direction; transfer: boolean }
  sum: { amount: DecimalString }
}

export interface CurrencyHolding {
  currency: string
  total: DecimalString
  accounts: number
  accountsWithoutBalance: number
  oldestAsOf: IsoDate | null
  isDefault: boolean
}

export interface BillShortfall {
  accountId: Uuid
  accountName: string
  balance: DecimalString
  due: DecimalString
}

export type TrendStep = 'day' | 'week' | 'month'

export interface BalanceTrendPoint {
  date: IsoDate
  total: DecimalString
}

export interface BalanceTrend {
  currency: string
  points: BalanceTrendPoint[]
}

export interface UpcomingBills {
  currency: string
  total: DecimalString
  count: number
  windowDays: number
  shortfalls: BillShortfall[]
  omittedShortfalls: number
}

export interface UpcomingBillsResult {
  currencies: UpcomingBills[]
  omittedCurrencies: number
}

export interface AttentionItem {
  kind: AttentionKind
  at: IsoDateTime
  bankSession: Pick<BankSession, 'id' | 'aspspName' | 'validUntil'> | null
  account: Pick<Account, 'id' | 'displayName' | 'currency'> | null
  syncRun: Pick<SyncRun, 'id' | 'status' | 'errorCode'> | null
  gap: BalanceGap | null
}

export interface BalanceGap {
  from: IsoDate
  amount: DecimalString
  currency: string
  others: number
}

export type RecurringFrequency = 'monthly' | 'quarterly' | 'yearly'
export type RecurringPricing = 'fixed' | 'varying'
export type RecurringStanding = 'due' | 'late' | 'ended'
export type RecurringTiming = 'upcoming' | 'awaiting' | 'overdue' | 'paid' | 'ended'
export const categoryReasons = [
  'manual',
  'merchantHistory',
  'bankWording',
  'person',
  'descriptorCategory',
  'cardCategory',
  'income',
  'none',
] as const
export type CategoryReason = (typeof categoryReasons)[number]

export interface PriceIncreaseAlert {
  kind: 'price_increase'
  id: Uuid
  name: string
  currency: string
  from: DecimalString
  to: DecimalString
  changedOn: IsoDate
  unread: boolean
  logoUrl: string | null
}

export interface InviteLockedAlert {
  kind: 'invite_locked'
  id: Uuid
  email: string
  unread: boolean
}

export type Alert = PriceIncreaseAlert | InviteLockedAlert

export interface NotificationPreferences {
  priceAlertEmails: boolean
}

export interface PriceChange {
  from: DecimalString
  changedOn: IsoDate
}

export interface RecurringSeries {
  id: Uuid
  payeeKey: string
  name: string
  currency: string
  amount: DecimalString
  frequency: RecurringFrequency
  pricing: RecurringPricing
  standing: RecurringStanding
  timing: RecurringTiming
  status: 'active' | 'dismissed'
  origin: 'detected' | 'user'
  lastSeen: IsoDate
  occurrences: number
  priceChange: PriceChange | null
  priceChangeRecent: boolean
  nextExpected: IsoDate
  category: Category | null
  logo: LogoRef | null
}

export type RecurringShow = 'all' | 'due' | 'maybe'

export type RecurringGroupKind = 'to_pay' | 'paid' | 'later' | 'maybe' | 'ended' | 'matches' | 'hidden'

export type RecurringTotalKind = 'to_pay' | 'paid' | 'month' | 'maybe'

export interface CurrencyTotal {
  currency: string
  amount: DecimalString
}

export interface RecurringEntry {
  group: RecurringGroupKind
  series: RecurringSeries
}

export interface RecurringTotal {
  kind: RecurringTotalKind
  totals: CurrencyTotal[]
  omitted: number
}

export interface RecurringView {
  month: IsoDate
  groups: RecurringGroupKind[]
  hidden: number
  summary: RecurringTotal[]
  searching: boolean
  matched: number
  following: number
  empty: boolean
}

export interface RecurringPayment {
  id: Uuid
  date: IsoDate
  amount: DecimalString
  currency: string
  accountName: string
}

export interface TabTotal {
  currency: string
  spent: DecimalString
  received: DecimalString
}

export interface Tab {
  id: Uuid
  name: string
  note: string | null
  createdAt: IsoDateTime
  updatedAt: IsoDateTime
  first: IsoDate | null
  last: IsoDate | null
  count: number
  days: number
  totals: TabTotal[]
}

export interface LogoRef {
  url: string
}

export interface EventLogo extends LogoRef {
  website: string
}

export interface PayeeCurrencyFlow {
  currency: string
  paid: DecimalString
  received: DecimalString
  paidThisYear: DecimalString
  receivedThisYear: DecimalString
  count: number
}

export interface PayeeMonthFlow {
  month: IsoDate
  currency: string
  paid: DecimalString
  received: DecimalString
}

export interface PayeeSpan {
  count: number
  first: IsoDate
  last: IsoDate
}

export interface PayeeSummary {
  currencies: PayeeCurrencyFlow[]
  chartMonths: IsoDate[]
  months: PayeeMonthFlow[]
  span: PayeeSpan | null
}

export type PayeeFlow = 'paid' | 'received'

export interface PayeeStats {
  leading: PayeeFlow
  paidAny: boolean
  receivedAny: boolean
}

export interface PayeeProfile {
  aliases: PayeeMerge[]
  ownAccount: boolean
  category: Category | null
  stats: PayeeStats | null
}

export interface PayeeTotal {
  currency: string
  total: DecimalString
  count: number
}

export interface UncategorisedPayee {
  payeeKey: string | null
  name: string
  logo: LogoRef | null
  paymentCount: number
  totals: PayeeTotal[]
  lastBookedOn: IsoDate
}

export interface SimilarPayee {
  payeeKey: string
  name: string
  logo: LogoRef | null
  category: Category | null
  paymentCount: number
}

export interface LogoSettingsView {
  configured: boolean
}

export type DescriptorHealth = 'ok' | 'key_rejected' | 'unreachable' | 'key_unreadable'

export interface DescriptorSettingsView {
  configured: boolean
  health: DescriptorHealth | null
  remainingLookups: number | null
}

export interface CategoryScope {
  payeeKey?: string
  eventId?: Uuid
}

export interface SyncRun {
  id: Uuid | null
  trigger: SyncTrigger | null
  status: SyncStatus | null
  requestedAt: IsoDateTime | null
  startedAt: IsoDateTime | null
  finishedAt: IsoDateTime | null
  accountsSynced: number | null
  accountsFailed: number | null
  transactionsIngested: number | null
  entriesSkipped: number | null
  errorCode: string | null
}

export interface HistoryRun extends SyncRun {
  id: Uuid
  status: SyncStatus
  requestedAt: IsoDateTime
}

export interface SyncHistoryEntry {
  run: HistoryRun
  runs: number
  from: IsoDateTime
  to: IsoDateTime
}

export interface SyncAvailability {
  state: SyncAvailabilityState
  availableAt: IsoDateTime | null
  lastSyncedAt: IsoDateTime | null
}

export interface BankingCredential {
  id: Uuid | null
  appID: string | null
  createdAt: IsoDateTime | null
  updatedAt: IsoDateTime | null
}

export interface ApiKey {
  id: Uuid | null
  name: string | null
  prefix: string | null
  scope: Scope | null
  createdAt: IsoDateTime | null
  expiresAt: IsoDateTime | null
  lastUsedAt: IsoDateTime | null
  revokedAt: IsoDateTime | null
}

export interface OAuthGrant {
  id: Uuid | null
  clientName: string | null
  clientKind: OAuthClientKind | null
  scope: Scope | null
  createdAt: IsoDateTime | null
  lastUsedAt: IsoDateTime | null
  revokedAt: IsoDateTime | null
}

export type AuthMode = 'builtin' | 'oidc' | 'proxy'

export interface SetupStatus {
  needsAdmin: boolean
  mailConfigured: boolean
  authMode: AuthMode
  signInUrl: string | null
  signOutUrl: string | null
  providerName: string | null
}

export interface Bootstrap {
  setup: SetupStatus
  viewer: Viewer | null
}

export interface Invite {
  id: Uuid | null
  email: string | null
  createdAt: IsoDateTime | null
  expiresAt: IsoDateTime | null
  usedAt: IsoDateTime | null
  revokedAt: IsoDateTime | null
}

export interface Bank {
  name: string
  country: string
  logo: string | null
}

export interface BankCountry {
  code: string
  name: string
  default: boolean
}

export interface InviteCodeFormat {
  alphabet: string
  length: number
  groupLength: number
}

export interface ConsentRequest {
  clientName: string
  clientKind: OAuthClientKind
  redirectHost: string
  requestedScope: Scope
  expiresAt: IsoDateTime
}

export interface TransactionFilter {
  accountID?: Uuid
  direction?: Direction
  from?: IsoDate
  to?: IsoDate
  min?: DecimalString
  max?: DecimalString
  text?: string
  category?: Uuid | 'none'
  payee?: string
  event?: Uuid
}
