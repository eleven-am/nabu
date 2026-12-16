import { readFragment, type FragmentOf, type ResultOf, type VariablesOf } from 'gql.tada'
import type {
  Account,
  AuthMode,
  AccountOption,
  BankLine,
  ApiKey,
  AttentionItem,
  BalanceTrend,
  BankCountry,
  Balance,
  BankSession,
  BankingCredential,
  Category,
  CategorySpending,
  CurrencyHolding,
  DecimalString,
  UpcomingBillsResult,
  UncategorisedPayee,
  HeldAccount,
  RecurringEntry,
  SimilarPayee,
  PayeeSummary,
  PayeeProfile,
  RecurringView,
  Direction,
  Invite,
  MailSettingsView,
  MonthlyTotals,
  MonthTotal,
  OAuthGrant,
  SetupStatus,
  RecurringPayment,
  RecurringSeries,
  Alert,
  SyncAvailability,
  SyncHistoryEntry,
  SyncRun,
  LedgerEvent,
  Tab,
  TransactionFilter,
  TransactionGroup,
  Viewer,
  Uuid,
} from '@/lib/contract/types'
import {
  ApiKeyFields,
  BankingCredentialFields,
  CategoryFields,
  CategoryRefFields,
  InviteFields,
  MailSettingsFields,
  OauthGrantFields,
  RecurringPaymentFields,
  TabFields,
  RecurringSeriesFields,
  AlertFields,
  SyncRunFields,
  SetupFields,
  ViewerFields,
  EventFields,
  AccountFields,
  BankSessionFields,
  BalancePointFields,
  type ACCOUNT_BY_ID,
  type ACCOUNT_OPTIONS,
  type ATTENTION,
  type BALANCE_TREND,
  type BANK_ACCOUNTS,
  type BANK_COUNTRIES,
  type EVENT_RECORDS,
  type HOLDINGS,
  type MONTHLY_HISTORY,
  type CATEGORY_TOTALS,
  type SYNC_AVAILABILITY,
  type SYNC_HISTORY,
  type UPCOMING_BILLS,
  type UNCATEGORISED_PAYEES,
  type SIMILAR_PAYEES,
  type PAYEE_SUMMARY,
  type PAYEE_PROFILE,
  type RECURRING_VIEW,
  type RECURRING_ENTRIES,
  type TRANSACTION_FEED,
  type FLOW_TOTALS,
  type MONTH_TOTALS,
} from './documents'
import { DataError } from '@/lib/golem/failures'

type WireDirection = 'CRDT' | 'DBIT'

const directionByWire: Record<WireDirection, Direction> = { CRDT: 'credit', DBIT: 'debit' }
const wireByDirection: Record<Direction, WireDirection> = { credit: 'CRDT', debit: 'DBIT' }

export function wireDirection(direction: Direction): WireDirection {
  return wireByDirection[direction]
}

export function directionOf(wire: WireDirection): Direction {
  return directionByWire[wire]
}

export function required<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new DataError({ kind: 'contractMismatch' })
  return value
}

const authModes: ReadonlySet<string> = new Set<AuthMode>(['builtin', 'oidc', 'proxy'])

function authModeOf(wire: string): AuthMode {
  if (!authModes.has(wire)) throw new DataError({ kind: 'contractMismatch' })
  return wire as AuthMode
}

export function setupOf(fragment: FragmentOf<typeof SetupFields>): SetupStatus {
  const { needsAdmin, mailConfigured, authMode, signInUrl, signOutUrl, providerName } = readFragment(SetupFields, fragment)
  return { needsAdmin, mailConfigured, authMode: authModeOf(authMode), signInUrl, signOutUrl, providerName }
}

export function viewerOf(fragment: FragmentOf<typeof ViewerFields> | null): Viewer | null {
  if (fragment === null) return null
  const { id, username, role, email } = readFragment(ViewerFields, fragment)
  return { id, username, role, email }
}

export function categoryOf(fragment: FragmentOf<typeof CategoryFields>): Category {
  const { id, name, color, builtinKey } = readFragment(CategoryFields, fragment)
  return { id: required(id), name: required(name), color: required(color), builtinKey }
}

function categoryRefOf(fragment: FragmentOf<typeof CategoryRefFields>): Category {
  const { id, name, color, builtinKey } = readFragment(CategoryRefFields, fragment)
  return { id, name, color, builtinKey }
}

export function alertOf(fragment: FragmentOf<typeof AlertFields>): Alert {
  const row = readFragment(AlertFields, fragment)
  if (row.kind === 'invite_locked') return { kind: 'invite_locked', id: required(row.id), email: required(row.inviteEmail), unread: row.readAt === null }
  return {
    kind: 'price_increase',
    id: required(row.id),
    name: row.name,
    currency: required(row.currency),
    from: required(row.fromAmount),
    to: required(row.toAmount),
    changedOn: required(row.changedOn),
    unread: row.readAt === null,
    logoUrl: row.logo?.url ?? null,
  }
}

export function recurringOf(fragment: FragmentOf<typeof RecurringSeriesFields>): RecurringSeries {
  const row = readFragment(RecurringSeriesFields, fragment)
  return {
    id: required(row.id),
    payeeKey: required(row.payeeKey),
    name: row.name,
    currency: required(row.currency),
    amount: required(row.amount),
    frequency: required(row.frequency),
    pricing: required(row.pricing),
    standing: row.standing,
    timing: row.timing,
    status: required(row.status),
    origin: required(row.origin),
    lastSeen: required(row.lastSeen),
    occurrences: required(row.occurrences),
    priceChange: row.previousAmount !== null && row.priceChangedOn !== null ? { from: row.previousAmount, changedOn: row.priceChangedOn } : null,
    priceChangeRecent: row.priceChangeRecent,
    nextExpected: row.nextExpected,
    category: row.category ? categoryRefOf(row.category) : null,
    logo: row.logo,
  }
}

export function recurringPaymentOf(fragment: FragmentOf<typeof RecurringPaymentFields>): RecurringPayment {
  const row = readFragment(RecurringPaymentFields, fragment)
  return { id: required(row.id), date: required(row.date), amount: required(row.amount), currency: required(row.currency), accountName: row.accountName }
}

export function tabOf(fragment: FragmentOf<typeof TabFields>): Tab {
  return readFragment(TabFields, fragment)
}

export function syncRunOf(fragment: FragmentOf<typeof SyncRunFields>): SyncRun {
  return readFragment(SyncRunFields, fragment)
}

export function syncHistoryOf(data: ResultOf<typeof SYNC_HISTORY>): SyncHistoryEntry[] {
  return data.syncHistory.items.map((entry) => {
    const run = syncRunOf(entry.run)
    return { run: { ...run, id: required(run.id), status: required(run.status), requestedAt: required(run.requestedAt) }, runs: entry.runs, from: entry.from, to: entry.to }
  })
}

export function apiKeyOf(fragment: FragmentOf<typeof ApiKeyFields>): ApiKey {
  const row = readFragment(ApiKeyFields, fragment)
  return { ...row, lastUsedAt: null }
}

export function inviteOf(fragment: FragmentOf<typeof InviteFields>): Invite {
  return readFragment(InviteFields, fragment)
}

export function grantOf(fragment: FragmentOf<typeof OauthGrantFields>): OAuthGrant {
  return { ...readFragment(OauthGrantFields, fragment), clientKind: null }
}

export function bankingCredentialOf(fragment: FragmentOf<typeof BankingCredentialFields>): BankingCredential {
  return readFragment(BankingCredentialFields, fragment)
}

export function mailSettingsOf(fragment: FragmentOf<typeof MailSettingsFields> | null): MailSettingsView | null {
  if (fragment === null) return null
  const row = readFragment(MailSettingsFields, fragment)
  return { host: row.host, port: row.port, username: row.username, fromAddress: row.fromAddress, security: row.security, passwordSet: row.passwordSet, updatedAt: row.updatedAt }
}

export function holdingsOf(data: ResultOf<typeof HOLDINGS>): CurrencyHolding[] {
  return data.holdings
}

export function upcomingBillsOf(data: ResultOf<typeof UPCOMING_BILLS>): UpcomingBillsResult {
  return data.upcomingBills
}

export function uncategorisedPayeesOf(data: ResultOf<typeof UNCATEGORISED_PAYEES>): UncategorisedPayee[] {
  return data.uncategorisedPayees.items
}

export function similarPayeesOf(data: ResultOf<typeof SIMILAR_PAYEES>): SimilarPayee[] {
  return data.similarPayees.items.map((payee) => ({ ...payee, category: payee.category ? categoryRefOf(payee.category) : null }))
}

export function payeeSummaryOf(data: ResultOf<typeof PAYEE_SUMMARY>): PayeeSummary {
  return data.payeeSummary
}

export function payeeProfileOf(data: ResultOf<typeof PAYEE_PROFILE>): PayeeProfile {
  const { aliases, ownAccount, category, flow } = data.payeeProfile
  return { aliases, ownAccount, category: category ? categoryOf(category) : null, stats: flow }
}

export function recurringViewOf(data: ResultOf<typeof RECURRING_VIEW>): RecurringView {
  const view = data.recurringView
  return {
    month: view.month,
    groups: view.groups,
    hidden: view.hidden,
    summary: view.summary,
    searching: view.searching,
    matched: view.matched,
    following: view.following,
    empty: view.empty,
  }
}

export function recurringEntriesOf(data: ResultOf<typeof RECURRING_ENTRIES>): RecurringEntry[] {
  return data.recurringEntries.items.map((entry) => ({ group: entry.group, series: recurringOf(entry.series) }))
}

export function availabilityOf(data: ResultOf<typeof SYNC_AVAILABILITY>): SyncAvailability {
  return data.syncAvailability
}

export function attentionOf(data: ResultOf<typeof ATTENTION>): AttentionItem[] {
  return data.attention.items.map((item) => ({ kind: item.kind, at: item.at, bankSession: item.bankSession, account: item.account, syncRun: item.syncRun, gap: item.gap }))
}

export function balanceTrendOf(data: ResultOf<typeof BALANCE_TREND>): BalanceTrend[] {
  return data.balanceTrend.map((trend) => ({ currency: trend.currency, points: trend.points.map((point) => ({ date: point.date, total: point.total })) }))
}

export function monthlyHistoryOf(data: ResultOf<typeof MONTHLY_HISTORY>): MonthlyTotals[] {
  return data.monthlyHistory.map((month) => ({
    year: month.year,
    month: month.month,
    entries: month.entries.map((entry) => ({ ...entry, direction: directionOf(entry.direction) })),
  }))
}

export function categorySpendingOf({ categoryTotals }: ResultOf<typeof CATEGORY_TOTALS>): CategorySpending {
  return {
    categories: categoryTotals.categories.map((entry) => ({ currency: entry.currency, total: entry.total, count: entry.count, category: entry.category ? categoryOf(entry.category) : null })),
    coverage: categoryTotals.coverage,
  }
}

function accountOf(fragment: FragmentOf<typeof AccountFields>): Account {
  return { ...readFragment(AccountFields, fragment), currentBalance: null, balanceHistory: [] }
}

function bankSessionOf(fragment: FragmentOf<typeof BankSessionFields>): BankSession {
  return readFragment(BankSessionFields, fragment)
}

function balancePointOf(accountID: Uuid | null, fragment: FragmentOf<typeof BalancePointFields>): Balance {
  const point = readFragment(BalancePointFields, fragment)
  return { id: null, accountID, balanceType: null, asOf: point.asOf, amount: point.amount, currency: null }
}

const regionNames = new Intl.DisplayNames(['en'], { type: 'region' })

export function bankCountriesOf(data: ResultOf<typeof BANK_COUNTRIES>): BankCountry[] {
  return data.bankCountries
    .map((country) => ({ code: country.code, name: regionNames.of(country.code) ?? country.code, default: country.default }))
    .sort((a, b) => a.name.localeCompare(b.name))
}

type HeldAccountRow = Omit<NonNullable<ResultOf<typeof ACCOUNT_BY_ID>['account']>, 'balanceHistory'>
type BalancePointRow = FragmentOf<typeof BalancePointFields>

function heldAccountOf(row: HeldAccountRow, points: readonly BalancePointRow[]): HeldAccount | null {
  if (row.bankSession === null) return null
  const account = accountOf(row)
  const history = points.map((point) => balancePointOf(account.id, point))
  return { account: { ...account, balanceHistory: history, currentBalance: history.at(-1) ?? null }, session: bankSessionOf(row.bankSession) }
}

export function bankAccountsOf(data: ResultOf<typeof BANK_ACCOUNTS>): HeldAccount[] {
  return data.accounts.flatMap((row) => heldAccountOf(row, row.balanceTrace) ?? [])
}

export function heldAccountByIdOf({ account }: ResultOf<typeof ACCOUNT_BY_ID>): HeldAccount | null {
  return account === null ? null : heldAccountOf(account, account.balanceHistory)
}

export function accountOptionsOf(data: ResultOf<typeof ACCOUNT_OPTIONS>): AccountOption[] {
  return data.accounts.map((account) => ({ id: required(account.id), name: account.displayName }))
}

export function canonicalDecimal(value: string): DecimalString {
  const [whole = '', fraction = ''] = value.split('.')
  const integer = whole.replace(/^0+(?=\d)/, '')
  const decimals = fraction.replace(/0+$/, '')
  return (decimals === '' ? integer : `${integer}.${decimals}`) as DecimalString
}

export function filterVariablesOf(filter: TransactionFilter): VariablesOf<typeof MONTH_TOTALS> {
  return {
    account: filter.accountID,
    direction: filter.direction && wireDirection(filter.direction),
    from: filter.from,
    to: filter.to,
    min: filter.min && canonicalDecimal(filter.min),
    max: filter.max && canonicalDecimal(filter.max),
    text: filter.text,
    category: filter.category,
    payee: filter.payee,
    event: filter.event,
  }
}

export function feedVariablesOf(filter: TransactionFilter, take: number, viewedFrom = filter.accountID): VariablesOf<typeof TRANSACTION_FEED> {
  return { ...filterVariablesOf(filter), viewedFrom, take }
}

export function monthTotalOf(row: ResultOf<typeof MONTH_TOTALS>['monthTotals'][number]): MonthTotal {
  return { month: row.month, currency: row.currency, spent: row.spent ?? null, received: row.received ?? null }
}

type BankLineRow = ResultOf<typeof EVENT_RECORDS>['eventRecords']['items'][number]

export function bankLinesOf(data: ResultOf<typeof EVENT_RECORDS>): BankLine[] {
  return data.eventRecords.items.map(bankLineOf)
}

function bankLineOf(row: BankLineRow): BankLine {
  return {
    id: required(row.id),
    accountID: required(row.accountID),
    accountName: row.accountName,
    date: required(row.effectiveDate),
    amount: required(row.amount),
    currency: required(row.currency),
    direction: directionOf(required(row.direction)),
    text: row.remittanceInformation ?? '',
  }
}

export type ListedEvent = FragmentOf<typeof EventFields> & { shownDirection: { direction: WireDirection } | null }

export function eventOf(listed: ListedEvent): LedgerEvent {
  const row = readFragment(EventFields, listed)
  return {
    id: required(row.id),
    kind: required(row.kind),
    moveKind: required(row.moveKind),
    date: required(row.date),
    amount: required(row.amount),
    currency: required(row.currency),
    direction: directionOf(required(row.direction)),
    shownDirection: listed.shownDirection && directionOf(listed.shownDirection.direction),
    accountID: required(row.accountID),
    accountName: row.accountName,
    faceRecordID: required(row.faceRecordID),
    counterAccountID: row.counterAccountID,
    counterAccountName: row.counterAccount?.name ?? null,
    counterLabel: row.counterLabel ?? '',
    counterAmount: row.counterAmount,
    counterCurrency: row.counterCurrency,
    payeeKey: row.payeeKey ?? '',
    payeeName: row.payeeName,
    payeeMerge: row.payeeMerge,
    description: row.description ?? '',
    category: row.category ? categoryOf(row.category) : null,
    categoryReason: required(row.categoryReason),
    groupedBy: required(row.groupedBy),
    doubt: required(row.doubt),
    pending: row.status === 'pending',
    logo: row.logo ?? null,
    recurringOffer: row.recurringOffer,
    lineCount: required(row._count?.records),
  }
}

export function flowGroupOf(row: ResultOf<typeof FLOW_TOTALS>['flowTotals'][number]): TransactionGroup {
  return { key: { bucket: row.bucket, direction: directionOf(row.direction), transfer: row.transfer }, sum: { amount: row.total } }
}
