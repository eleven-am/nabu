package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// CreatedInvite is the result of createInvite: the raw invite code, shown only this once,
// the stored invite row (without its hash), and whether an invitation email was
// queued.
type CreatedInvite struct {
	// Code is the single-use invitation code.
	Code string `golem:"graphql=code"`
	// Invite is the invitation record created for the recipient.
	Invite golem.Row[Invite] `golem:"graphql=invite"`
	// Emailed reports whether an invitation email was sent.
	Emailed bool `golem:"graphql=emailed"`
}

// CreatedApiKey is the result of createApiKey: the raw key, shown only this once, and
// the stored key row (without its hash).
type CreatedApiKey struct {
	// Key is the bearer secret shown only at creation.
	Key string `golem:"graphql=key"`
	// ApiKey is the metadata for the newly issued key.
	ApiKey golem.Row[ApiKey] `golem:"graphql=apiKey"`
}

// BankAuthorization is the result of startBankConnection: the bank URL the user must
// visit to grant access.
type BankAuthorization struct {
	// AuthorizationURL is the bank address the caller opens to authorize access.
	AuthorizationURL string `golem:"graphql=authorizationUrl"`
}

// Bank is a bank of the banking provider's catalogue: its name and country code.
type Bank struct {
	// Name is the display name returned by the bank provider.
	Name string `golem:"graphql=name"`
	// Country is the country where the bank can be connected.
	Country string `golem:"graphql=country"`
}

// BankCountry is a country code the catalogue offers banks in; Default marks the
// country the caller most likely wants first.
type BankCountry struct {
	// Code is the bank country code.
	Code string `golem:"graphql=code"`
	// Default marks the suggested country for the next bank connection.
	Default bool `golem:"graphql=default"`
}

// MonthlySummaryEntry is the counted total of one direction (credit received or debit
// spent) in one currency, with the number of events it sums.
type MonthlySummaryEntry struct {
	// Direction distinguishes money in from money out.
	Direction Direction `golem:"graphql=direction"`
	// Currency is the currency used for this total.
	Currency string `golem:"graphql=currency"`
	// Total is the sum of included amounts in this currency.
	Total golem.Decimal `golem:"graphql=total"`
	// Count is the number of events in the total.
	Count int32 `golem:"graphql=count"`
}

// AttentionKind names why a banking item needs the user's attention. Their order of
// urgency is consent expired or revoked, sync failed, consent expiring, sync partial,
// unusable account currency, then balance gap.
type AttentionKind string

const (
	// AttentionConsentExpiring marks a current bank connection about to expire.
	AttentionConsentExpiring AttentionKind = "consent_expiring"
	// AttentionConsentExpired marks a current bank connection that has expired.
	AttentionConsentExpired AttentionKind = "consent_expired"
	// AttentionConsentRevoked marks a current bank connection that was revoked.
	AttentionConsentRevoked AttentionKind = "consent_revoked"
	// AttentionSyncFailed marks that the latest finished sync failed.
	AttentionSyncFailed AttentionKind = "sync_failed"
	// AttentionSyncPartial marks that the latest finished sync only partly succeeded.
	AttentionSyncPartial AttentionKind = "sync_partial"
	// AttentionCurrencyUnusable marks an account whose currency cannot be used for totals.
	AttentionCurrencyUnusable AttentionKind = "account_currency_unusable"
	// AttentionBalanceGap marks an account whose recorded balances disagree with its booked
	// movements.
	AttentionBalanceGap AttentionKind = "balance_gap"
)

// GolemEnum registers the GraphQL values of AttentionKind.
func (AttentionKind) GolemEnum() golem.EnumSpec[AttentionKind] {
	return golem.DefineEnum(
		golem.EnumValue(AttentionConsentExpiring, golem.GraphQLValue("consent_expiring")),
		golem.EnumValue(AttentionConsentExpired, golem.GraphQLValue("consent_expired")),
		golem.EnumValue(AttentionConsentRevoked, golem.GraphQLValue("consent_revoked")),
		golem.EnumValue(AttentionSyncFailed, golem.GraphQLValue("sync_failed")),
		golem.EnumValue(AttentionSyncPartial, golem.GraphQLValue("sync_partial")),
		golem.EnumValue(AttentionCurrencyUnusable, golem.GraphQLValue("account_currency_unusable")),
		golem.EnumValue(AttentionBalanceGap, golem.GraphQLValue("balance_gap")),
	)
}

// SyncAvailabilityState says whether the caller may request a sync now, or why not.
type SyncAvailabilityState string

const (
	// SyncAvailable means a sync may be requested.
	SyncAvailable SyncAvailabilityState = "available"
	// SyncAvailabilityCooldown means the last sync finished too recently; AvailableAt says when
	// the next one is allowed.
	SyncAvailabilityCooldown SyncAvailabilityState = "cooldown"
	// SyncNoCredentials means no banking credentials are configured yet.
	SyncNoCredentials SyncAvailabilityState = "no_credentials"
	// SyncNoActiveSession means the caller has no usable bank connection to sync.
	SyncNoActiveSession SyncAvailabilityState = "no_active_session"
	// SyncReadOnly means the caller's credential is read-only and cannot request syncs.
	SyncReadOnly SyncAvailabilityState = "read_only"
	// SyncDailyLimitReached means the bank's allowance of unattended syncs for the day is used
	// up.
	SyncDailyLimitReached SyncAvailabilityState = "daily_limit_reached"
)

// GolemEnum registers the GraphQL values of SyncAvailabilityState.
func (SyncAvailabilityState) GolemEnum() golem.EnumSpec[SyncAvailabilityState] {
	return golem.DefineEnum(
		golem.EnumValue(SyncAvailable, golem.GraphQLValue("available")),
		golem.EnumValue(SyncAvailabilityCooldown, golem.GraphQLValue("cooldown")),
		golem.EnumValue(SyncNoCredentials, golem.GraphQLValue("no_credentials")),
		golem.EnumValue(SyncNoActiveSession, golem.GraphQLValue("no_active_session")),
		golem.EnumValue(SyncReadOnly, golem.GraphQLValue("read_only")),
		golem.EnumValue(SyncDailyLimitReached, golem.GraphQLValue("daily_limit_reached")),
	)
}

// CategoryTotal is the counted spending in one currency filed under one category (nil
// Category means uncategorised), with the number of events.
type CategoryTotal struct {
	// Currency is the currency of the categorised spending.
	Currency string `golem:"graphql=currency"`
	// Category is the spending category, when one was assigned.
	Category *golem.Row[Category] `golem:"graphql=category"`
	// Total is the net amount spent in this category.
	Total golem.Decimal `golem:"graphql=total"`
	// Count is the number of events contributing to the total.
	Count int32 `golem:"graphql=count"`
}

// MonthlyTotalsResult is the received and spent totals of one calendar month, per
// currency and direction.
type MonthlyTotalsResult struct {
	// Year is the calendar year of the totals.
	Year int32 `golem:"graphql=year"`
	// Month is the calendar month numbered from 1 to 12.
	Month int32 `golem:"graphql=month"`
	// Entries contains the totals per direction and currency.
	Entries []MonthlySummaryEntry `golem:"graphql=entries"`
}

// ActivityStart is the first month in which the caller has counted income or spending;
// Month is nil when there is none.
type ActivityStart struct {
	// Month is the first day of the earliest month with counted activity, if any.
	Month *golem.Date `golem:"graphql=month"`
}

// MonthlySummaryResult is one month's received and spent totals plus the spending
// broken down by category.
type MonthlySummaryResult struct {
	// Year is the calendar year requested.
	Year int32 `golem:"graphql=year"`
	// Month is the calendar month requested, numbered from 1 to 12.
	Month int32 `golem:"graphql=month"`
	// Entries contains the totals per direction and currency.
	Entries []MonthlySummaryEntry `golem:"graphql=entries"`
	// Categories breaks spending down by category.
	Categories []CategoryTotal `golem:"graphql=categories"`
}

// CurrencyHolding is what the caller holds in one currency: the sum of the accounts'
// current balances, how many accounts that covers, how many of them have no usable
// balance, the oldest balance date among them, and whether this is the default
// currency (the largest holding).
type CurrencyHolding struct {
	// Currency is the currency of these holdings.
	Currency string `golem:"graphql=currency"`
	// Total is the sum of the available current balances.
	Total golem.Decimal `golem:"graphql=total"`
	// Accounts counts the accounts in this currency.
	Accounts int32 `golem:"graphql=accounts"`
	// AccountsWithoutBalance counts accounts without a usable current balance.
	AccountsWithoutBalance int32 `golem:"graphql=accountsWithoutBalance"`
	// OldestAsOf is the oldest date among the balances contributing to the total.
	OldestAsOf *golem.Date `golem:"graphql=oldestAsOf"`
	// IsDefault marks the currency selected as the default from the holdings ranking.
	IsDefault bool `golem:"graphql=isDefault"`
}

// BillShortfall is an account whose current balance is below the bills due from it
// within the window.
type BillShortfall struct {
	// AccountID identifies the account expected to pay the bills.
	AccountID golem.UUID `golem:"graphql=accountId"`
	// AccountName is the paying account’s display name.
	AccountName string `golem:"graphql=accountName"`
	// Balance is the current balance of the paying account.
	Balance golem.Decimal `golem:"graphql=balance"`
	// Due is the total expected to come due on that account.
	Due golem.Decimal `golem:"graphql=due"`
}

// CurrencyUpcomingBills sums the recurring payments due in one currency within the next
// WindowDays days, with their count, the accounts that cannot cover them
// (Shortfalls, capped; OmittedShortfalls counts the ones left out).
type CurrencyUpcomingBills struct {
	// Currency is the currency of the upcoming bills.
	Currency string `golem:"graphql=currency"`
	// Total is the total expected to come due in this currency.
	Total golem.Decimal `golem:"graphql=total"`
	// Count is the number of upcoming bills in this currency.
	Count int32 `golem:"graphql=count"`
	// WindowDays is the number of days covered by the forecast.
	WindowDays int32 `golem:"graphql=windowDays"`
	// Shortfalls lists paying accounts whose balances fall short.
	Shortfalls []BillShortfall `golem:"graphql=shortfalls"`
	// OmittedShortfalls counts additional shortfalls omitted from the list.
	OmittedShortfalls int32 `golem:"graphql=omittedShortfalls"`
}

// UpcomingBillsResult is the upcoming bills per currency, capped, with the number of
// currencies left out.
type UpcomingBillsResult struct {
	// Currencies contains one forecast for each currency shown.
	Currencies []CurrencyUpcomingBills `golem:"graphql=currencies"`
	// OmittedCurrencies counts additional currencies omitted from the forecast.
	OmittedCurrencies int32 `golem:"graphql=omittedCurrencies"`
}

// BalanceTrendPoint is the total balance across accounts at the end of one step.
type BalanceTrendPoint struct {
	// Date identifies the date of the balance point.
	Date golem.Date `golem:"graphql=date"`
	// Total is the combined balance at this point.
	Total golem.Decimal `golem:"graphql=total"`
}

// CurrencyBalanceTrend is the balance trend of one currency as one point per step.
type CurrencyBalanceTrend struct {
	// Currency is the currency of the balance series.
	Currency string `golem:"graphql=currency"`
	// Points contains the balance observations for the requested period.
	Points []BalanceTrendPoint `golem:"graphql=points"`
}

// PayeeTotal is the total paid to a payee in one currency, with the payment count.
type PayeeTotal struct {
	// Currency is the currency of the payee total.
	Currency string `golem:"graphql=currency"`
	// Total is the net amount paid to the payee in this currency.
	Total golem.Decimal `golem:"graphql=total"`
	// Count is the number of payments included.
	Count int32 `golem:"graphql=count"`
}

// UncategorisedPayee is a payee whose payments have no category: its key (nil for the
// group of payments that have no payee key), display name, logo,
// number of payments, totals per currency and the date of the latest booked payment.
type UncategorisedPayee struct {
	// PayeeKey identifies the payee, when known.
	PayeeKey *string `golem:"graphql=payeeKey"`
	// Name is the display label for the payee or the unlabelled payment group.
	Name string `golem:"graphql=name"`
	// Logo points to the available merchant logo.
	Logo *MerchantLogoRef `golem:"graphql=logo"`
	// PaymentCount counts the payments in this group.
	PaymentCount int32 `golem:"graphql=paymentCount"`
	// Totals contains the spending totals by currency.
	Totals []PayeeTotal `golem:"graphql=totals"`
	// LastBookedOn is the most recent booked payment date in the group.
	LastBookedOn golem.Date `golem:"graphql=lastBookedOn"`
}

// SimilarPayee is a payee resembling a given one: key, name, logo, current category (nil
// when none) and payment count.
type SimilarPayee struct {
	// PayeeKey identifies the suggested payee.
	PayeeKey string `golem:"graphql=payeeKey"`
	// Name is the suggested payee’s display name.
	Name string `golem:"graphql=name"`
	// Logo points to the available merchant logo.
	Logo *MerchantLogoRef `golem:"graphql=logo"`
	// Category is the category associated with the suggestion, if any.
	Category *CategoryRef `golem:"graphql=category"`
	// PaymentCount counts payments associated with the suggested payee.
	PaymentCount int32 `golem:"graphql=paymentCount"`
}

// AttentionItem is one thing needing attention. Kind says which, and exactly one of
// BankSession (consent kinds), SyncRun (sync kinds) or Account (currency and balance
// gap kinds) identifies the subject; Gap details a balance gap; At is the moment the
// issue concerns (expiry, sync finish, account update or gap date).
type AttentionItem struct {
	// Kind identifies the issue that needs attention.
	Kind AttentionKind `golem:"graphql=kind"`
	// BankSession is the affected bank connection, when applicable.
	BankSession *golem.Row[BankSession] `golem:"graphql=bankSession"`
	// Account is the affected account, when applicable.
	Account *golem.Row[Account] `golem:"graphql=account"`
	// SyncRun is the affected sync run, when applicable.
	SyncRun *golem.Row[SyncRun] `golem:"graphql=syncRun"`
	// Gap describes a balance discrepancy, when applicable.
	Gap *BalanceGapNotice `golem:"graphql=gap"`
	// At is the date used to sort this issue among others of equal urgency.
	At time.Time `golem:"graphql=at"`
}

// BalanceGapNotice describes the latest stretch where an account's balance changed by
// more than its booked movements explain: the date it starts, the unexplained
// amount, the currency and how many other gaps exist.
type BalanceGapNotice struct {
	// From is the first date of the unexplained balance change.
	From golem.Date `golem:"graphql=from"`
	// Amount is the balance movement not explained by booked transactions.
	Amount golem.Decimal `golem:"graphql=amount"`
	// Currency is the currency of the discrepancy.
	Currency string `golem:"graphql=currency"`
	// Others counts the other balance gaps on this account.
	Others int32 `golem:"graphql=others"`
}

// SyncAvailabilityResult says whether a sync may be requested (State), when it
// becomes possible if it is cooling down (AvailableAt) and when the last sync
// finished (LastSyncedAt).
type SyncAvailabilityResult struct {
	// State explains whether a sync can start and what blocks it if it cannot.
	State SyncAvailabilityState `golem:"graphql=state"`
	// AvailableAt is the earliest known time a blocked sync may start.
	AvailableAt *time.Time `golem:"graphql=availableAt"`
	// LastSyncedAt is when the last sync completed, when known.
	LastSyncedAt *time.Time `golem:"graphql=lastSyncedAt"`
}

// SetupStatusResult is what a sign-in screen needs before anyone is signed in: whether
// the first admin must be created, whether mail is configured, the auth mode, and
// the external sign-in and sign-out URLs and provider name when set.
type SetupStatusResult struct {
	// NeedsAdmin reports whether built-in sign-in still needs its first administrator.
	NeedsAdmin bool `golem:"graphql=needsAdmin"`
	// MailConfigured reports whether a mail server is configured.
	MailConfigured bool `golem:"graphql=mailConfigured"`
	// AuthMode selects the sign-in flow that the client should present.
	AuthMode string `golem:"graphql=authMode"`
	// SignInURL is the external provider sign-in address, when supplied.
	SignInURL *string `golem:"graphql=signInUrl"`
	// SignOutURL is the external provider sign-out address, when supplied.
	SignOutURL *string `golem:"graphql=signOutUrl"`
	// ProviderName is the name to display for the external sign-in provider.
	ProviderName *string `golem:"graphql=providerName"`
}

// PayeeMerge says an event's payee was merged into another payee: the key and name of
// the payee it was merged under and where the merge came from (AliasSource: none, website or user).
type PayeeMerge struct {
	// PayeeKey identifies the payee the original was merged into.
	PayeeKey string `golem:"graphql=payeeKey"`
	// Name is the display name of the destination payee.
	Name string `golem:"graphql=name"`
	// Source explains where the merge decision came from.
	Source AliasSource `golem:"graphql=source"`
}

// MailSettingsView is the mail server configuration as shown to an administrator. The
// password is never returned; PasswordSet says whether one is stored.
type MailSettingsView struct {
	// Host is the mail server hostname.
	Host string `golem:"graphql=host"`
	// Port is the mail server connection port.
	Port int32 `golem:"graphql=port"`
	// Username is the user name used to authenticate to the mail server.
	Username string `golem:"graphql=username"`
	// FromAddress is the sender address used for outgoing mail.
	FromAddress string `golem:"graphql=fromAddress"`
	// Security selects the mail connection security mode.
	Security MailSecurity `golem:"graphql=security"`
	// PasswordSet reports whether a mail password is stored.
	PasswordSet bool `golem:"graphql=passwordSet"`
	// UpdatedAt is when the mail configuration last changed.
	UpdatedAt time.Time `golem:"graphql=updatedAt"`
}

// MerchantLogoRef points at a stored merchant logo: the URL serving it and the
// merchant's website domain.
type MerchantLogoRef struct {
	// URL is the address that serves the logo image.
	URL string `golem:"graphql=url"`
	// Website is the merchant website domain associated with the logo.
	Website string `golem:"graphql=website"`
}

// AccountRef is an account's id and display name.
type AccountRef struct {
	// ID identifies the referenced account.
	ID golem.UUID `golem:"graphql=id"`
	// Name is the referenced account’s display label.
	Name string `golem:"graphql=name"`
}

// CategoryRef is a category's id, name and colour, and its built-in key when the
// category is one of the built-ins.
type CategoryRef struct {
	// ID identifies the referenced category.
	ID golem.UUID `golem:"graphql=id"`
	// Name is the spending label shown to the user.
	Name string `golem:"graphql=name"`
	// Color is the palette swatch for the label.
	Color CategoryColor `golem:"graphql=color"`
	// BuiltinKey is the built-in category key, if the category has one.
	BuiltinKey *string `golem:"graphql=builtinKey"`
}

// LogoSettingsView says whether a logo provider API key is configured.
type LogoSettingsView struct {
	// Configured reports whether the logo provider key is set.
	Configured bool `golem:"graphql=configured"`
}

// DescriptorHealth is the state of the configured descriptor-lookup provider key.
type DescriptorHealth string

const (
	// DescriptorHealthy means the key works.
	DescriptorHealthy DescriptorHealth = "ok"
	// DescriptorKeyRejected means the provider refused the key.
	DescriptorKeyRejected DescriptorHealth = "key_rejected"
	// DescriptorUnreachable means the provider could not be reached or timed out.
	DescriptorUnreachable DescriptorHealth = "unreachable"
	// DescriptorKeyUnreadable means the stored key could not be unsealed.
	DescriptorKeyUnreadable DescriptorHealth = "key_unreadable"
)

// GolemEnum registers the GraphQL values of DescriptorHealth.
func (DescriptorHealth) GolemEnum() golem.EnumSpec[DescriptorHealth] {
	return golem.DefineEnum(
		golem.EnumValue(DescriptorHealthy, golem.GraphQLValue("ok")),
		golem.EnumValue(DescriptorKeyRejected, golem.GraphQLValue("key_rejected")),
		golem.EnumValue(DescriptorUnreachable, golem.GraphQLValue("unreachable")),
		golem.EnumValue(DescriptorKeyUnreadable, golem.GraphQLValue("key_unreadable")),
	)
}

// DescriptorSettingsView says whether a descriptor-lookup key is configured, and if so
// its Health and the lookups the provider says remain.
type DescriptorSettingsView struct {
	// Configured reports whether the descriptor provider key is set.
	Configured bool `golem:"graphql=configured"`
	// Health is the status of the latest provider check, when available.
	Health *DescriptorHealth `golem:"graphql=health"`
	// RemainingLookups is the remaining lookup allowance reported by the provider, when available.
	RemainingLookups *int32 `golem:"graphql=remainingLookups"`
}

// CreateInviteArgs are the invitee's email and an optional lifetime in days.
type CreateInviteArgs struct {
	// Email is the intended invitation recipient.
	Email string `golem:"graphql=email"`
	// ExpiresInDays sets the invitation lifetime in days.
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

// RevokeInviteArgs name the invite to revoke.
type RevokeInviteArgs struct {
	// ID identifies the invitation to revoke.
	ID golem.UUID `golem:"graphql=id"`
}

// CreateApiKeyArgs are the key's name and optional scope (default read) and lifetime in
// days.
type CreateApiKeyArgs struct {
	// Name labels the key on the access settings page.
	Name string `golem:"graphql=name"`
	// Scope sets the permissions granted by the key.
	Scope golem.InputValue[Scope] `golem:"graphql=scope"`
	// ExpiresInDays sets the key lifetime in days.
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

// RevokeApiKeyArgs name the API key to revoke.
type RevokeApiKeyArgs struct {
	// ID identifies the API key to revoke.
	ID golem.UUID `golem:"graphql=id"`
}

// SetBankingCredentialsArgs are the banking provider application id and its PEM
// encoded RSA private key.
type SetBankingCredentialsArgs struct {
	// AppID identifies the application at the banking provider.
	AppID string `golem:"graphql=appId"`
	// PrivateKeyPEM is the PEM-encoded signing key for the banking application.
	PrivateKeyPEM string `golem:"graphql=privateKeyPem"`
}

// StartBankConnectionArgs name the bank and its country to connect.
type StartBankConnectionArgs struct {
	// AspspName is the bank name returned by the provider catalogue.
	AspspName string `golem:"graphql=aspspName"`
	// Country is the country in which to connect the bank.
	Country string `golem:"graphql=country"`
}

// RequestSyncArgs optionally limit a sync to one bank session; without it all of the
// caller's connections are synced.
type RequestSyncArgs struct {
	// BankSessionID narrows the sync request to one bank connection when supplied.
	BankSessionID golem.InputValue[golem.UUID] `golem:"graphql=bankSessionId"`
}

// RevokeOAuthGrantArgs name the OAuth grant to revoke.
type RevokeOAuthGrantArgs struct {
	// ID identifies the authorization grant to revoke.
	ID golem.UUID `golem:"graphql=id"`
}

// BanksArgs select the banks of a country, optionally filtered by a name search.
type BanksArgs struct {
	// Country is the country whose available banks should be listed.
	Country string `golem:"graphql=country"`
	// Search narrows the list by bank name when supplied.
	Search golem.InputValue[string] `golem:"graphql=search"`
}

// BankCountriesArgs is the (empty) argument set of the bankCountries query.
type BankCountriesArgs struct{}

// FlowTotal is the counted money moved in one direction, optionally within one date
// bucket. Transfer marks totals of moves between the caller's own accounts, which
// are only reported when viewing a single account.
type FlowTotal struct {
	// Bucket is the first date of the reporting bucket, when grouped by time.
	Bucket *golem.Date `golem:"graphql=bucket"`
	// Direction indicates whether the flow is money in or money out.
	Direction Direction `golem:"graphql=direction"`
	// Total is the sum of amounts represented by the entry.
	Total golem.Decimal `golem:"graphql=total"`
	// Transfer marks a transfer leg shown for a selected account.
	Transfer bool `golem:"graphql=transfer"`
}

// MonthTotal is one currency's totals for one month: Spent and Received, each nil
// when the direction was filtered out.
type MonthTotal struct {
	// Month is the first day of the reporting month.
	Month golem.Date `golem:"graphql=month"`
	// Currency is the currency of the monthly amounts.
	Currency string `golem:"graphql=currency"`
	// Spent is the spending total, when spending was requested.
	Spent *golem.Decimal `golem:"graphql=spent"`
	// Received is the income total, when income was requested.
	Received *golem.Decimal `golem:"graphql=received"`
}

// FlowTotalsArgs select the totals: the bucket size, the currency, the inclusive date
// range and optionally one account.
type FlowTotalsArgs struct {
	// By selects how dates are grouped for reporting.
	By FlowBucket `golem:"graphql=by"`
	// Currency limits the report to this currency.
	Currency string `golem:"graphql=currency"`
	// From is the first day included in the report.
	From golem.Date `golem:"graphql=from"`
	// To is the last day included in the report.
	To golem.Date `golem:"graphql=to"`
	// Account narrows the report to one account and includes its transfer legs.
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

// CategoryTotalsArgs select the currency and inclusive date range of the spending
// breakdown.
type CategoryTotalsArgs struct {
	// Currency is the currency whose spending is being analysed.
	Currency string `golem:"graphql=currency"`
	// From is the first day included in the category report.
	From golem.Date `golem:"graphql=from"`
	// To is the last day included in the category report.
	To golem.Date `golem:"graphql=to"`
}

// MonthlySummaryArgs name the calendar month to summarise.
type MonthlySummaryArgs struct {
	// Year selects the calendar year for the summary.
	Year int32 `golem:"graphql=year"`
	// Month selects the calendar month from 1 to 12.
	Month int32 `golem:"graphql=month"`
}

// MonthlyHistoryArgs optionally set how many months to return (1 to 24, default 12).
type MonthlyHistoryArgs struct {
	// Months sets the number of months to include, ending with the current month.
	Months golem.InputValue[int32] `golem:"graphql=months"`
}

// ActivityStartArgs is the (empty) argument set of the activityStart query.
type ActivityStartArgs struct{}

// HoldingsArgs is the (empty) argument set of the holdings query.
type HoldingsArgs struct{}

// BalanceTrendArgs select the trend: the inclusive date range, the step (day, week or
// month) and optionally one account.
type BalanceTrendArgs struct {
	// From is the start date for the balance series.
	From golem.Date `golem:"graphql=from"`
	// To is the end date for the balance series.
	To golem.Date `golem:"graphql=to"`
	// Step selects day, week or month observations.
	Step FlowBucket `golem:"graphql=step"`
	// Account narrows the series to one account when supplied.
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

// AttentionArgs is the (empty) argument set of the attention list.
type AttentionArgs struct{}

// UpcomingBillsArgs is the (empty) argument set of the upcomingBills query.
type UpcomingBillsArgs struct{}

// SyncHistoryArgs is the (empty) argument set of the syncHistory list.
type SyncHistoryArgs struct{}

// SyncAvailabilityArgs optionally limit the check to one bank session.
type SyncAvailabilityArgs struct {
	// BankSessionID narrows the availability check to one bank connection when supplied.
	BankSessionID golem.InputValue[golem.UUID] `golem:"graphql=bankSessionId"`
}

// ViewerArgs is the (empty) argument set of the viewer query.
type ViewerArgs struct{}

// SetupStatusArgs is the (empty) argument set of the setupStatus query.
type SetupStatusArgs struct{}

// LogoSettingsArgs is the (empty) argument set of the logoSettings query.
type LogoSettingsArgs struct{}

// LogoFieldArgs is the (empty) argument set of the computed logo fields.
type LogoFieldArgs struct{}

// PayeeFieldArgs is the (empty) argument set of the computed payee fields.
type PayeeFieldArgs struct{}

// DescriptorSettingsArgs is the (empty) argument set of the descriptorSettings query.
type DescriptorSettingsArgs struct{}

// UpdateDescriptorSettingsArgs carry the new descriptor provider key; null removes it.
type UpdateDescriptorSettingsArgs struct {
	// APIKey is the new descriptor provider key; null removes the existing key.
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

// SetMerchantWebsiteArgs name a merchant and its website domain; omitting the domain
// clears the user's choice.
type SetMerchantWebsiteArgs struct {
	// MerchantKey identifies the merchant whose website is being set.
	MerchantKey string `golem:"graphql=merchantKey"`
	// Domain is the merchant website domain; omission clears the override.
	Domain golem.InputValue[string] `golem:"graphql=domain"`
}

// UpdateLogoSettingsArgs carry the new logo provider key; null removes it.
type UpdateLogoSettingsArgs struct {
	// APIKey is the new logo provider key; null removes the existing key.
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

// MailSettingsArgs is the (empty) argument set of the mailSettings query.
type MailSettingsArgs struct{}

// SendTestEmailArgs is the (empty) argument set of the sendTestEmail mutation.
type SendTestEmailArgs struct{}

// SetMyEmailArgs carry the caller's new email address.
type SetMyEmailArgs struct {
	// Email is the new email address for the signed-in user.
	Email string `golem:"graphql=email"`
}

// UpdateMailSettingsArgs are the mail server host, port, username, optional password
// (omitted keeps it, null or empty clears it), from address and connection security.
type UpdateMailSettingsArgs struct {
	// Host is the outgoing mail server hostname.
	Host string `golem:"graphql=host"`
	// Port is the outgoing mail server port.
	Port int32 `golem:"graphql=port"`
	// Username is the user name for mail server authentication.
	Username string `golem:"graphql=username"`
	// Password replaces the password when supplied; null or empty clears it.
	Password golem.InputValue[string] `golem:"graphql=password"`
	// FromAddress is the sender address for outgoing mail.
	FromAddress string `golem:"graphql=fromAddress"`
	// Security selects the transport security mode for outgoing mail.
	Security MailSecurity `golem:"graphql=security"`
}

// AccountBalanceArgs is the (empty) argument set of the computed account balance
// fields.
type AccountBalanceArgs struct{}

// ChangePasswordArgs are the caller's current and new passwords.
type ChangePasswordArgs struct {
	// CurrentPassword confirms the caller knows the current password.
	CurrentPassword string `golem:"graphql=currentPassword"`
	// NewPassword is the replacement password to store.
	NewPassword string `golem:"graphql=newPassword"`
}

// CreateCategoryArgs are the new category's name and colour.
type CreateCategoryArgs struct {
	// Name is the display label for the new spending category.
	Name string `golem:"graphql=name"`
	// Color sets the palette swatch for the new category.
	Color CategoryColor `golem:"graphql=color"`
}

// UpdateCategoryArgs name the category and the optional new name and colour; a null
// value is refused.
type UpdateCategoryArgs struct {
	// ID identifies the category to edit.
	ID golem.UUID `golem:"graphql=id"`
	// Name replaces the label when supplied.
	Name golem.InputValue[string] `golem:"graphql=name"`
	// Color replaces the palette swatch when supplied.
	Color golem.InputValue[CategoryColor] `golem:"graphql=color"`
}

// DeleteCategoryArgs name the category to delete.
type DeleteCategoryArgs struct {
	// ID identifies the category whose label and assignments will be removed.
	ID golem.UUID `golem:"graphql=id"`
}

// CategoryScopeInput says what a category change applies to: exactly one of a payee
// (by key) or a single event.
type CategoryScopeInput struct {
	// PayeeKey selects a payee’s transactions and is exclusive with the event ID.
	PayeeKey golem.InputValue[string] `golem:"graphql=payeeKey"`
	// EventID selects one transaction and is exclusive with the payee key.
	EventID golem.InputValue[golem.UUID] `golem:"graphql=eventId"`
}

// AssignCategoryArgs are the scope and the category to assign; for one event, no
// category leaves the event uncategorised.
type AssignCategoryArgs struct {
	// Scope selects either one event or a payee’s transactions.
	Scope CategoryScopeInput `golem:"graphql=scope"`
	// CategoryID identifies the category to apply; omit for an uncategorised event.
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// AssignCategoryToPayeesArgs list up to 50 payee keys to file under one category.
type AssignCategoryToPayeesArgs struct {
	// PayeeKeys identifies up to 50 payees to categorise.
	PayeeKeys []string `golem:"graphql=payeeKeys"`
	// CategoryID identifies the spending category to apply to the selected payees.
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// UncategorisedPayeesArgs is the (empty) argument set of the uncategorisedPayees list.
type UncategorisedPayeesArgs struct{}

// EventsToCheckArgs is the (empty) argument set of the eventsToCheck list.
type EventsToCheckArgs struct{}

// SimilarPayeesArgs name a payee and optionally a category; payees already in that
// category are left out.
type SimilarPayeesArgs struct {
	// PayeeKey identifies the payee whose similar names are sought.
	PayeeKey string `golem:"graphql=payeeKey"`
	// CategoryID excludes payees already mostly filed in this category when supplied.
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// AssignCategoryToSimilarPayeesArgs name a payee and the category to file all of its
// similar payees under.
type AssignCategoryToSimilarPayeesArgs struct {
	// PayeeKey identifies the payee to use as the similarity reference.
	PayeeKey string `golem:"graphql=payeeKey"`
	// CategoryID identifies the category to apply to matching payees.
	CategoryID golem.UUID `golem:"graphql=categoryId"`
}

// ResetCategoryArgs give the scope whose category choice is forgotten.
type ResetCategoryArgs struct {
	// Scope selects the event or payee whose manual category choice should be forgotten.
	Scope CategoryScopeInput `golem:"graphql=scope"`
}

// MergeRecordsArgs name two ledger lines to treat as one event.
type MergeRecordsArgs struct {
	// RecordID identifies one bank line to group into the same transaction.
	RecordID golem.UUID `golem:"graphql=recordId"`
	// OtherRecordID identifies the second bank line to include in the grouped transaction.
	OtherRecordID golem.UUID `golem:"graphql=otherRecordId"`
}

// RecordCorrectionArgs name the ledger line a correction applies to.
type RecordCorrectionArgs struct {
	// RecordID identifies the bank line to classify as income.
	RecordID golem.UUID `golem:"graphql=recordId"`
}

// MarkMoveArgs name the line to mark as a move between the caller's own accounts,
// optionally the other account, and whether to remember this payee as an own-account
// payee so its future lines are treated as moves.
type MarkMoveArgs struct {
	// RecordID identifies the bank line to classify as an internal transfer.
	RecordID golem.UUID `golem:"graphql=recordId"`
	// AccountID identifies the other account in the transfer when known.
	AccountID golem.InputValue[golem.UUID] `golem:"graphql=accountId"`
	// AlwaysForPayee records the payee as an own-account payee for future transfers.
	AlwaysForPayee bool `golem:"graphql=alwaysForPayee"`
}

// SamePayeeArgs name a payee and the payee it is the same as.
type SamePayeeArgs struct {
	// PayeeKey identifies the payee whose payments should be refiled.
	PayeeKey string `golem:"graphql=payeeKey"`
	// SameAs identifies the canonical payee that should receive those payments.
	SameAs string `golem:"graphql=sameAs"`
}

// NotSamePayeeArgs name the payee that must not be merged into another.
type NotSamePayeeArgs struct {
	// PayeeKey identifies the payee that must remain separate from potential matches.
	PayeeKey string `golem:"graphql=payeeKey"`
}

// MarkRecurringArgs name the purchase to mark as recurring, its frequency and
// optionally its pricing.
type MarkRecurringArgs struct {
	// EventID identifies the purchase used to anchor the recurring series.
	EventID golem.UUID `golem:"graphql=eventId"`
	// Frequency sets the expected interval between payments.
	Frequency RecurringFrequency `golem:"graphql=frequency"`
	// Pricing describes the pricing pattern if the caller knows it.
	Pricing golem.InputValue[RecurringPricing] `golem:"graphql=pricing"`
}

// DismissRecurringArgs name the recurring series to dismiss.
type DismissRecurringArgs struct {
	// SeriesID identifies the recurring series to hide and exclude from detection.
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

// RestoreRecurringArgs name the recurring series to restore.
type RestoreRecurringArgs struct {
	// SeriesID identifies the recurring series to restore after dismissal.
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

// RecurringSeriesFieldArgs is the (empty) argument set of the computed recurring series
// fields.
type RecurringSeriesFieldArgs struct{}

// BankSessionFieldArgs is the (empty) argument set of the computed bank session fields.
type BankSessionFieldArgs struct{}

// AccountFieldArgs is the (empty) argument set of the computed account fields.
type AccountFieldArgs struct{}

// RecurringListArgs optionally restrict the recurring list to one series or one payee.
type RecurringListArgs struct {
	// SeriesID limits the list to a single recurring series when supplied.
	SeriesID golem.InputValue[golem.UUID] `golem:"graphql=seriesId"`
	// PayeeKey limits the list to recurring payments for this payee when supplied.
	PayeeKey golem.InputValue[string] `golem:"graphql=payeeKey"`
}

// RecurringPaymentsArgs name the series whose payments are listed.
type RecurringPaymentsArgs struct {
	// SeriesID identifies the recurring series whose payments should be listed.
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

// RecurringSeriesOfEventArgs name the event whose recurring series is looked up.
type RecurringSeriesOfEventArgs struct {
	// EventID identifies the transaction whose recurring series should be found.
	EventID golem.UUID `golem:"graphql=eventId"`
}

// AlertListArgs is the (empty) argument set of the alert list.
type AlertListArgs struct{}

// MarkAlertsReadArgs is the (empty) argument set of the markAlertsRead mutation.
type MarkAlertsReadArgs struct{}

// DismissAlertArgs name the alert to dismiss.
type DismissAlertArgs struct {
	// AlertID identifies the alert to remove from the active list.
	AlertID golem.UUID `golem:"graphql=alertId"`
}

// NotificationPreferencesArgs is the (empty) argument set of the notificationPreferences
// query.
type NotificationPreferencesArgs struct{}

// UpdateNotificationPreferencesArgs set whether price alert emails are sent.
type UpdateNotificationPreferencesArgs struct {
	// PriceAlertEmails controls whether to send emails when a recurring price changes.
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

// NotificationPreferencesView is the caller's notification choices.
type NotificationPreferencesView struct {
	// PriceAlertEmails reports whether recurring price changes trigger email notifications.
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

// TransactionFeedArgs filter the transaction feed; all given filters apply together.
// Account: events with a line on the account. Direction: debit or credit. From and To:
// inclusive date range. Min and Max: amount range. Text: case-insensitive match on
// the bank's names and remittance text and on payee names. Category: a category id,
// or none for uncategorised. Payee: a payee key or name. Event: one event id.
type TransactionFeedArgs struct {
	// Account limits the feed to transactions that touch the selected account.
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
	// Direction limits the feed to incoming or outgoing transactions.
	Direction golem.InputValue[Direction] `golem:"graphql=direction"`
	// From is the earliest eligible transaction date, inclusive.
	From golem.InputValue[golem.Date] `golem:"graphql=from"`
	// To is the latest eligible transaction date, inclusive.
	To golem.InputValue[golem.Date] `golem:"graphql=to"`
	// Min is the smallest eligible transaction amount.
	Min golem.InputValue[golem.Decimal] `golem:"graphql=min"`
	// Max is the largest eligible transaction amount.
	Max golem.InputValue[golem.Decimal] `golem:"graphql=max"`
	// Text matches bank descriptions, remittance text and payee names.
	Text golem.InputValue[string] `golem:"graphql=text"`
	// Category selects a category by ID or uses none for uncategorised transactions.
	Category golem.InputValue[string] `golem:"graphql=category"`
	// Payee selects a payee by its key or display name.
	Payee golem.InputValue[string] `golem:"graphql=payee"`
	// Event limits the feed to one event when supplied.
	Event golem.InputValue[golem.UUID] `golem:"graphql=event"`
}

// DefineGraphQL registers nabu's GraphQL schema with golem: the output and input
// types, then every mutation, query and live list with its row limits and the row
// changes that invalidate it.
func DefineGraphQL(graphql *golem.GraphQLSchema) {
	golem.Output[CreatedInvite](graphql, "CreatedInvite")
	golem.Output[CreatedApiKey](graphql, "CreatedApiKey")
	golem.Output[BankAuthorization](graphql, "BankAuthorization")
	golem.Output[Bank](graphql, "Bank")
	golem.Output[BankCountry](graphql, "BankCountry")
	golem.Output[MonthlySummaryEntry](graphql, "MonthlySummaryEntry")
	golem.Output[FlowTotal](graphql, "FlowTotal")
	golem.Output[MonthTotal](graphql, "MonthTotal")
	golem.Output[CategoryTotal](graphql, "CategoryTotal")
	golem.Output[MonthlyTotalsResult](graphql, "MonthlyTotals", golem.ObjectFieldMaxItems("Entries", 100))
	golem.Output[ActivityStart](graphql, "ActivityStart")
	golem.Output[MonthlySummaryResult](graphql, "MonthlySummary", golem.ObjectFieldMaxItems("Entries", 100), golem.ObjectFieldMaxItems("Categories", 500))
	golem.Input[CategoryScopeInput](graphql, "CategoryScopeInput")
	golem.Output[CurrencyHolding](graphql, "CurrencyHolding")
	golem.Output[BillShortfall](graphql, "BillShortfall")
	golem.Output[CurrencyUpcomingBills](graphql, "UpcomingBills", golem.ObjectFieldMaxItems("Shortfalls", maxBillShortfalls))
	golem.Output[UpcomingBillsResult](graphql, "UpcomingBillsResult", golem.ObjectFieldMaxItems("Currencies", maxSummaryCurrencies))
	golem.Output[BalanceTrendPoint](graphql, "BalanceTrendPoint")
	golem.Output[CurrencyBalanceTrend](graphql, "CurrencyBalanceTrend", golem.ObjectFieldMaxItems("Points", maxTrendPoints))
	golem.Output[BalanceGapNotice](graphql, "BalanceGap")
	golem.Output[PayeeTotal](graphql, "PayeeTotal")
	golem.Output[PayeeCurrencyFlow](graphql, "PayeeCurrencyFlow")
	golem.Output[PayeeMonthFlow](graphql, "PayeeMonthFlow")
	golem.Output[PayeeSpan](graphql, "PayeeSpan")
	golem.Output[PayeeSummaryResult](graphql, "PayeeSummary", golem.ObjectFieldMaxItems("Currencies", maxPayeeCurrencies), golem.ObjectFieldMaxItems("ChartMonths", payeeChartMonths), golem.ObjectFieldMaxItems("Months", payeeChartMonths*maxPayeeCurrencies))
	golem.Output[UncategorisedPayee](graphql, "UncategorisedPayee", golem.ObjectFieldMaxItems("Totals", maxPayeeCurrencies))
	golem.Output[SimilarPayee](graphql, "SimilarPayee")
	golem.Output[AttentionItem](graphql, "AttentionItem")
	golem.Output[SyncAvailabilityResult](graphql, "SyncAvailability")
	golem.Output[SyncHistoryEntry](graphql, "SyncHistoryEntry")
	golem.Output[MerchantLogoRef](graphql, "LogoRef")
	golem.Output[CategoryRef](graphql, "CategoryRef")
	golem.Output[AccountRef](graphql, "AccountRef")
	golem.Output[LogoSettingsView](graphql, "LogoSettingsView")
	golem.Output[DescriptorSettingsView](graphql, "DescriptorSettingsView")
	golem.Output[SetupStatusResult](graphql, "SetupStatus")
	golem.Output[PayeeMerge](graphql, "PayeeMerge")
	golem.Output[MailSettingsView](graphql, "MailSettingsView")
	golem.Output[NotificationPreferencesView](graphql, "NotificationPreferencesView")
	golem.Output[RecurringOffer](graphql, "RecurringOffer")
	golem.Output[PayeeFlowView](graphql, "PayeeStats")
	golem.Output[PayeeProfileView](graphql, "PayeeProfile", golem.ObjectFieldMaxItems("Aliases", maxPayeeAliases))
	golem.Output[CurrencyTotal](graphql, "CurrencyTotal")
	golem.Output[RecurringEntry](graphql, "RecurringEntry")
	golem.Output[RecurringTotal](graphql, "RecurringTotal", golem.ObjectFieldMaxItems("Totals", maxSummaryCurrencies))
	golem.Output[RecurringViewResult](graphql, "RecurringView",
		golem.ObjectFieldMaxItems("Groups", maxRecurringGroups),
		golem.ObjectFieldMaxItems("Summary", maxRecurringTotals))
	golem.Output[CategorySpending](graphql, "CategorySpending", golem.ObjectFieldMaxItems("Categories", maxFlowGroups))
	golem.Output[InviteCodeFormatView](graphql, "InviteCodeFormat")
	golem.Output[ShownDirection](graphql, "ShownDirection")
	golem.Output[EventRecurringLink](graphql, "EventRecurringLink")
	golem.Output[TabTotal](graphql, "TabTotal")
	golem.Output[TabView](graphql, "TabView", golem.ObjectFieldMaxItems("Totals", maxSummaryCurrencies))

	golem.Mutation(graphql, "createInvite", CreateInvite)
	golem.Mutation(graphql, "revokeInvite", RevokeInvite)
	golem.Mutation(graphql, "createApiKey", CreateApiKey)
	golem.Mutation(graphql, "revokeApiKey", RevokeApiKey)
	golem.Mutation(graphql, "setBankingCredentials", SetBankingCredentials)
	golem.Mutation(graphql, "startBankConnection", StartBankConnection)
	golem.Mutation(graphql, "requestSync", RequestSync)
	golem.Mutation(graphql, "revokeOAuthGrant", RevokeOAuthGrant)
	golem.Mutation(graphql, "changePassword", ChangePassword)
	golem.Mutation(graphql, "setMyEmail", SetMyEmail)
	golem.Mutation(graphql, "setMerchantWebsite", SetMerchantWebsite)
	golem.Mutation(graphql, "updateLogoSettings", UpdateLogoSettings)
	golem.Mutation(graphql, "updateDescriptorSettings", UpdateDescriptorSettings)
	golem.Mutation(graphql, "updateMailSettings", UpdateMailSettings)
	golem.Mutation(graphql, "sendTestEmail", SendTestEmail)
	golem.Mutation(graphql, "createCategory", CreateCategory)
	golem.Mutation(graphql, "updateCategory", UpdateCategory)
	golem.Mutation(graphql, "deleteCategory", DeleteCategory)
	golem.Mutation(graphql, "assignCategory", AssignCategory)
	golem.Mutation(graphql, "assignCategoryToPayees", AssignCategoryToPayees)
	golem.Mutation(graphql, "assignCategoryToSimilarPayees", AssignCategoryToSimilarPayees)
	golem.Mutation(graphql, "resetCategory", ResetCategory)
	golem.Mutation(graphql, "mergeRecords", MergeRecords)
	golem.Mutation(graphql, "splitRecord", SplitRecord)
	golem.Mutation(graphql, "markMove", MarkMove)
	golem.Mutation(graphql, "markNotMove", MarkNotMove)
	golem.Mutation(graphql, "markRefund", MarkRefund)
	golem.Mutation(graphql, "markIncome", MarkIncome)
	golem.Mutation(graphql, "samePayee", SamePayee)
	golem.Mutation(graphql, "notSamePayee", NotSamePayee)
	golem.Mutation(graphql, "markRecurring", MarkRecurring)
	golem.Mutation(graphql, "dismissRecurring", DismissRecurring)
	golem.Mutation(graphql, "restoreRecurring", RestoreRecurring)
	golem.Mutation(graphql, "markAlertsRead", MarkAlertsRead)
	golem.Mutation(graphql, "dismissAlert", DismissAlert)
	golem.Mutation(graphql, "updateNotificationPreferences", UpdateNotificationPreferences)
	golem.Mutation(graphql, "createTab", CreateTab)
	golem.Mutation(graphql, "updateTab", UpdateTab)
	golem.Mutation(graphql, "deleteTab", DeleteTab)
	golem.Mutation(graphql, "addToTab", AddToTab)
	golem.Mutation(graphql, "removeFromTab", RemoveFromTab)
	golem.Query(graphql, "banks", Banks, golem.MaxItems(2000))
	golem.Query(graphql, "bankCountries", BankCountries, golem.MaxItems(250))
	golem.Query(graphql, "monthlySummary", MonthlySummary,
		golem.InvalidateRows[Event]("events", WatchOwnMonthEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date, Events.Amount, Events.Currency, Events.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnMonthCategories, Categories.Name, Categories.Color))
	golem.Query(graphql, "categoryTotals", CategoryTotals,
		golem.InvalidateRows[Event]("events", WatchOwnCategoryTotalEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date, Events.Amount, Events.Currency, Events.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnCategoryTotalCategories, Categories.Name, Categories.Color))
	golem.Query(graphql, "monthlyHistory", MonthlyHistory, golem.MaxItems(maxHistoryMonths),
		golem.InvalidateRows[Event]("events", WatchOwnHistoryEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date, Events.Amount, Events.Currency))
	golem.Query(graphql, "activityStart", ViewActivityStart,
		golem.InvalidateRows[Event]("events", WatchOwnActivityEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date))
	golem.Query(graphql, "flowTotals", FlowTotals, golem.MaxItems(maxFlowGroups),
		golem.InvalidateRows[Event]("events", WatchOwnFlowEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.Spend, Events.Received,
			Events.AccountID, Events.CounterAccountID, Events.CounterAmount, Events.CounterCurrency),
		golem.InvalidateRows[Record]("records", WatchOwnFlowRecords, Records.AccountID, Records.EventID))
	golem.Query(graphql, "monthTotals", MonthTotals, golem.MaxItems(maxFlowGroups),
		golem.InvalidateRows[Event]("events", WatchOwnFeedEvents,
			Events.Kind, Events.Status, Events.Doubt, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.PayeeKey, Events.CategoryID,
			Events.CounterAccountID, Events.CounterAmount, Events.CounterCurrency),
		golem.InvalidateRows[Record]("records", WatchOwnFeedRecords,
			Records.AccountID, Records.Direction, Records.CreditorName, Records.DebtorName, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchOwnFeedPayeeRules, PayeeRules.SameAs, PayeeRules.SameAsSource),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnFeedPayeeIdentities, PayeeIdentities.DisplayName))
	golem.Query(graphql, "holdings", Holdings, golem.MaxItems(50),
		golem.InvalidateRows[Account]("accounts", WatchOwnHoldingAccounts, Accounts.BankSessionID, Accounts.AccountType, Accounts.Currency),
		golem.InvalidateRows[Balance]("balances", WatchOwnHoldingBalances,
			Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency))
	golem.PageQuery(graphql, "attention", Attention,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(attentionRevision),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnAttentionSessions, BankSessions.AspspName, BankSessions.Status, BankSessions.ValidUntil),
		golem.InvalidateRows[SyncRun]("syncRuns", WatchOwnAttentionSyncRuns, SyncRuns.Status, SyncRuns.FinishedAt, SyncRuns.ErrorCode),
		golem.InvalidateRows[Account]("accounts", WatchOwnAttentionAccounts, Accounts.Name, Accounts.BankSessionID, Accounts.AccountType, Accounts.Currency),
		golem.InvalidateRows[Balance]("balances", WatchOwnAttentionBalances,
			Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency),
		golem.InvalidateRows[Record]("records", WatchOwnAttentionRecords,
			Records.AccountID, Records.Status, Records.EventID, Records.Direction, Records.Amount, Records.Currency, Records.EffectiveDate),
		golem.InvalidateRows[Event]("events", WatchOwnAttentionEvents,
			Events.Kind, Events.Status, Events.CounterAccountID, Events.Direction, Events.Amount, Events.Currency, Events.Date))
	golem.PageQuery(graphql, "recurringList", RecurringList,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(recurringListRevision),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnRecurringSeries,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
			RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences,
			RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn),
		golem.InvalidateRows[Event]("payments", WatchOwnPayments,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchLogoImages, LogoImages.Status))
	golem.Query(graphql, "recurringView", RecurringView,
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnViewSeries,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
			RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences,
			RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn),
		golem.InvalidateRows[Event]("payments", WatchOwnViewPayments,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnViewCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnViewPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchViewLogoImages, LogoImages.Status))
	golem.Query(graphql, "payeeSummary", PayeeSummary,
		golem.InvalidateRows[Event]("events", WatchPayeeSummaryEvents, Events.PayeeKey, Events.Counted, Events.Spend, Events.Received, Events.Currency, Events.Date))
	golem.PageQuery(graphql, "recurringEntries", RecurringEntries,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(recurringEntriesRevision),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnViewSeries,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
			RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences,
			RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn),
		golem.InvalidateRows[Event]("payments", WatchOwnViewPayments,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnViewCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnViewPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchViewLogoImages, LogoImages.Status))
	golem.Query(graphql, "payeeProfile", PayeeProfile,
		golem.InvalidateRows[Event]("events", WatchProfileEvents, Events.PayeeKey, Events.Kind, Events.CategoryID, Events.Date, Events.FaceRecordID,
			Events.Counted, Events.Currency, Events.Spend, Events.Received),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchProfileRules, PayeeRules.SameAs, PayeeRules.SameAsSource, PayeeRules.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchProfileCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchProfilePayeeIdentities, PayeeIdentities.DisplayName))
	golem.PageQuery(graphql, "openInvites", OpenInvites,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(accessListRevision),
		golem.InvalidateRows[Invite]("invites", WatchOwnInvites, Invites.UsedAt, Invites.RevokedAt, Invites.ExpiresAt))
	golem.PageQuery(graphql, "activeApiKeys", ActiveApiKeys,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(accessListRevision),
		golem.InvalidateRows[ApiKey]("apiKeys", WatchOwnApiKeys, ApiKeys.Name, ApiKeys.RevokedAt, ApiKeys.ExpiresAt))
	golem.PageQuery(graphql, "activeOAuthGrants", ActiveOAuthGrants,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(accessListRevision),
		golem.InvalidateRows[OAuthGrant]("oauthGrants", WatchOwnOAuthGrants, OAuthGrants.Scope, OAuthGrants.LastUsedAt, OAuthGrants.RevokedAt))
	golem.Query(graphql, "inviteCodeFormat", InviteCodeFormat)
	golem.PageQuery(graphql, "recurringPayments", RecurringPayments,
		golem.PageLimits(transactionFeedDefaultTake, transactionFeedMaxTake, transactionFeedMaxCandidates),
		golem.PageRevision(transactionFeedRevision),
		golem.InvalidateRows[RecurringSeries]("series", WatchSeriesOfPayments,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
			RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Origin,
			RecurringSerieses.LastSeen, RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn),
		golem.InvalidateRows[Event]("payments", WatchPaymentsOfSeries,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount, Events.AccountID),
		golem.InvalidateRows[Account]("accounts", WatchAccountsOfPayments, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchBankSessionsOfPayments, BankSessions.AspspName))
	golem.Query(graphql, "recurringSeriesOfEvent", RecurringSeriesOfEvent,
		golem.InvalidateRows[RecurringSeries]("series", WatchSeriesOfEvent,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
			RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen,
			RecurringSerieses.Occurrences, RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn),
		golem.InvalidateRows[Event]("payments", WatchPaymentsOfEvent,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount))
	golem.PageQuery(graphql, "alerts", ListAlerts,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(alertListRevision),
		golem.InvalidateRows[Alert]("alerts", WatchOwnAlerts, Alerts.Kind, Alerts.SeriesID, Alerts.FromAmount, Alerts.ToAmount, Alerts.Currency, Alerts.ChangedOn, Alerts.ReadAt, Alerts.DismissedAt),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchAlertPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchAlertLogoImages, LogoImages.Status))
	golem.Query(graphql, "alertUnreadCount", AlertUnreadCount,
		golem.InvalidateRows[Alert]("alerts", WatchOwnAlerts, Alerts.ReadAt, Alerts.DismissedAt))
	golem.Query(graphql, "notificationPreferences", ViewNotificationPreferences)
	golem.PageQuery(graphql, "transactionFeed", TransactionFeed,
		golem.PageLimits(transactionFeedDefaultTake, transactionFeedMaxTake, transactionFeedMaxCandidates),
		golem.PageRevision(transactionFeedRevision),
		golem.InvalidateRows[Event]("events", WatchOwnFeedEvents,
			Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.AccountID, Events.FaceRecordID,
			Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency, Events.PayeeKey, Events.RefundOfEventID,
			Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status, Events.Description),
		golem.InvalidateRows[Record]("records", WatchOwnFeedRecords,
			Records.AccountID, Records.Status, Records.BookingDate, Records.ValueDate, Records.TransactionDate, Records.EffectiveDate, Records.Amount,
			Records.Currency, Records.Direction, Records.CreditorName, Records.DebtorName, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchOwnFeedPayeeRules, PayeeRules.SameAs, PayeeRules.SameAsSource),
		golem.InvalidateRows[Category]("categories", WatchOwnFeedCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnFeedPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchFeedLogoImages, LogoImages.Status),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnFeedSeries, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Frequency, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Pricing, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen),
		golem.InvalidateRows[Account]("accounts", WatchOwnFeedAccounts, Accounts.Name, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnFeedBankSessions, BankSessions.AspspName))
	golem.Query(graphql, "visibleAccounts", VisibleAccounts, golem.MaxItems(visibleAccountLimit))
	golem.Query(graphql, balanceHistoryOperation, ReadBalanceHistory, golem.MaxItems(balanceHistoryMaxRows))
	golem.PageQuery(graphql, "bankConnectionPage", BankConnectionPage,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(bankConnectionPageRevision))
	golem.PageQuery(graphql, "categoryPage", CategoryPage,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision("name-id-asc-1"))
	golem.PageQuery(graphql, "eventRecords", EventRecords,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(eventRecordsRevision),
		golem.InvalidateRows[Record]("records", WatchOwnEventRecords,
			Records.AccountID, Records.Status, Records.EffectiveDate, Records.Amount, Records.Currency, Records.Direction, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[Account]("accounts", WatchOwnEventRecordAccounts, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnEventRecordBankSessions, BankSessions.AspspName))
	golem.Query(graphql, "upcomingBills", UpcomingBills,
		golem.InvalidateRows[RecurringSeries]("series", WatchUpcomingSeries,
			RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount,
			RecurringSerieses.Frequency, RecurringSerieses.Status, RecurringSerieses.LastSeen),
		golem.InvalidateRows[Event]("payments", WatchUpcomingPayments,
			Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.AccountID),
		golem.InvalidateRows[Balance]("balances", WatchUpcomingBalances,
			Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency),
		golem.InvalidateRows[Account]("accounts", WatchUpcomingAccounts, Accounts.BankSessionID, Accounts.IBAN, Accounts.Currency, Accounts.AccountType))
	golem.Query(graphql, "balanceTrend", BalanceTrend, golem.MaxItems(maxTrendCurrencies),
		golem.InvalidateRows[Balance]("balances", WatchTrendBalances,
			Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency),
		golem.InvalidateRows[Account]("accounts", WatchTrendAccounts, Accounts.Currency, Accounts.AccountType))
	golem.PageQuery(graphql, "uncategorisedPayees", UncategorisedPayees,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(payeeRankRevision),
		golem.InvalidateRows[Event]("events", WatchOwnReviewEvents,
			Events.PayeeKey, Events.Kind, Events.Currency, Events.Amount, Events.Date, Events.CategoryID),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnReviewPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchReviewLogoImages, LogoImages.Status))
	golem.PageQuery(graphql, "eventsToCheck", EventsToCheck,
		golem.PageLimits(transactionFeedDefaultTake, transactionFeedMaxTake, transactionFeedMaxCandidates),
		golem.PageRevision(transactionFeedRevision),
		golem.InvalidateRows[Event]("events", WatchOwnEventsToCheck,
			Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.AccountID, Events.FaceRecordID,
			Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency, Events.PayeeKey, Events.RefundOfEventID,
			Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status, Events.Description),
		golem.InvalidateRows[Record]("records", WatchOwnRecordsToCheck,
			Records.AccountID, Records.Status, Records.BookingDate, Records.ValueDate, Records.TransactionDate, Records.EffectiveDate, Records.Amount,
			Records.Currency, Records.Direction, Records.CreditorName, Records.DebtorName, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[Category]("categories", WatchOwnCategoriesToCheck, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchOwnPayeeRulesToCheck, PayeeRules.SameAs, PayeeRules.SameAsSource),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnPayeeIdentitiesToCheck, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchLogoImagesToCheck, LogoImages.Status),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnSeriesToCheck, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Frequency, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Pricing, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen),
		golem.InvalidateRows[Account]("accounts", WatchOwnAccountsToCheck, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnBankSessionsToCheck, BankSessions.AspspName))
	golem.PageQuery(graphql, "similarPayees", SimilarPayees,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(payeeRankRevision),
		golem.InvalidateRows[Event]("events", WatchOwnSimilarEvents, Events.PayeeKey, Events.Kind, Events.CategoryID),
		golem.InvalidateRows[PayeeRule]("rules", WatchOwnSimilarRules, PayeeRules.CategoryID),
		golem.InvalidateRows[Category]("categories", WatchOwnSimilarCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnSimilarPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain, PayeeIdentities.DescriptorNormalized),
		golem.InvalidateRows[LogoImage]("logoImages", WatchSimilarLogoImages, LogoImages.Status))
	golem.PageQuery(graphql, "tabs", ListTabs,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, listPageMaxCandidates),
		golem.PageRevision(tabListRevision),
		golem.InvalidateRows[Tab]("tabs", WatchOwnTabListTabs, Tabs.Name, Tabs.Note),
		golem.InvalidateRows[TabMember]("tabMembers", WatchOwnTabListTabMembers, TabMembers.TabID, TabMembers.RecordID),
		golem.InvalidateRows[Record]("records", WatchOwnTabListRecords, Records.EventID),
		golem.InvalidateRows[Event]("events", WatchOwnTabListEvents, Events.Date, Events.Currency, Events.Spend, Events.Received))
	golem.Query(graphql, "tab", ViewTab,
		golem.InvalidateRows[Tab]("tabs", WatchOwnTabViewTabs, Tabs.Name, Tabs.Note),
		golem.InvalidateRows[TabMember]("tabMembers", WatchOwnTabViewTabMembers, TabMembers.TabID, TabMembers.RecordID),
		golem.InvalidateRows[Record]("records", WatchOwnTabViewRecords, Records.EventID),
		golem.InvalidateRows[Event]("events", WatchOwnTabViewEvents, Events.Date, Events.Currency, Events.Spend, Events.Received))
	golem.Query(graphql, "eventTabs", EventTabs, golem.MaxItems(maxEventTabs),
		golem.InvalidateRows[Tab]("tabs", WatchOwnEventTabTabs, Tabs.UserID),
		golem.InvalidateRows[TabMember]("tabMembers", WatchOwnEventTabTabMembers, TabMembers.TabID, TabMembers.RecordID),
		golem.InvalidateRows[Record]("records", WatchOwnEventTabRecords, Records.EventID))
	golem.PageQuery(graphql, "tabTransactions", TabTransactions,
		golem.PageLimits(transactionFeedDefaultTake, transactionFeedMaxTake, transactionFeedMaxCandidates),
		golem.PageRevision(transactionFeedRevision),
		golem.InvalidateRows[TabMember]("tabMembers", WatchOwnTabTransactionTabMembers, TabMembers.TabID, TabMembers.RecordID),
		golem.InvalidateRows[Event]("events", WatchOwnTabTransactionEvents,
			Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.AccountID, Events.FaceRecordID,
			Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency, Events.PayeeKey, Events.RefundOfEventID,
			Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status, Events.Description),
		golem.InvalidateRows[Record]("records", WatchOwnTabTransactionRecords,
			Records.AccountID, Records.Status, Records.BookingDate, Records.ValueDate, Records.TransactionDate, Records.EffectiveDate, Records.Amount,
			Records.Currency, Records.Direction, Records.CreditorName, Records.DebtorName, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchOwnTabTransactionPayeeRules, PayeeRules.SameAs, PayeeRules.SameAsSource),
		golem.InvalidateRows[Category]("categories", WatchOwnTabTransactionCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnTabTransactionPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchOwnTabTransactionLogoImages, LogoImages.Status),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnTabTransactionSeries, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Frequency, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Pricing, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen),
		golem.InvalidateRows[Account]("accounts", WatchOwnTabTransactionAccounts, Accounts.Name, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnTabTransactionBankSessions, BankSessions.AspspName))
	golem.PageQuery(graphql, "tabSuggestions", TabSuggestions,
		golem.PageLimits(transactionFeedDefaultTake, transactionFeedMaxTake, transactionFeedMaxCandidates),
		golem.PageRevision(transactionFeedRevision),
		golem.InvalidateRows[TabMember]("tabMembers", WatchOwnTabSuggestionTabMembers, TabMembers.TabID, TabMembers.RecordID),
		golem.InvalidateRows[Event]("events", WatchOwnTabSuggestionEvents,
			Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.AccountID, Events.FaceRecordID,
			Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency, Events.PayeeKey, Events.RefundOfEventID,
			Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status, Events.Description),
		golem.InvalidateRows[Record]("records", WatchOwnTabSuggestionRecords,
			Records.AccountID, Records.Status, Records.BookingDate, Records.ValueDate, Records.TransactionDate, Records.EffectiveDate, Records.Amount,
			Records.Currency, Records.Direction, Records.CreditorName, Records.DebtorName, Records.RemittanceInformation, Records.EventID),
		golem.InvalidateRows[PayeeRule]("payeeRules", WatchOwnTabSuggestionPayeeRules, PayeeRules.SameAs, PayeeRules.SameAsSource),
		golem.InvalidateRows[Category]("categories", WatchOwnTabSuggestionCategories, Categories.Name, Categories.Color),
		golem.InvalidateRows[PayeeIdentity]("payeeIdentities", WatchOwnTabSuggestionPayeeIdentities, PayeeIdentities.DisplayName, PayeeIdentities.Domain),
		golem.InvalidateRows[LogoImage]("logoImages", WatchOwnTabSuggestionLogoImages, LogoImages.Status),
		golem.InvalidateRows[RecurringSeries]("series", WatchOwnTabSuggestionSeries, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Frequency, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount, RecurringSerieses.Pricing, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen),
		golem.InvalidateRows[Account]("accounts", WatchOwnTabSuggestionAccounts, Accounts.Name, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnTabSuggestionBankSessions, BankSessions.AspspName))
	golem.PageQuery(graphql, "syncHistory", SyncHistory,
		golem.PageLimits(listPageDefaultTake, listPageMaxTake, syncHistoryMaxCandidates),
		golem.PageRevision(syncHistoryRevision),
		golem.InvalidateRows[SyncRun]("syncRuns", WatchOwnSyncHistory,
			SyncRuns.Status, SyncRuns.StartedAt, SyncRuns.FinishedAt, SyncRuns.AccountsSynced, SyncRuns.AccountsFailed,
			SyncRuns.TransactionsIngested, SyncRuns.EntriesSkipped, SyncRuns.ErrorCode))
	golem.Query(graphql, "syncAvailability", SyncAvailability,
		golem.InvalidateRows[SyncRun]("syncRuns", WatchOwnAvailabilitySyncRuns, SyncRuns.Status, SyncRuns.FinishedAt),
		golem.InvalidateRows[BankSession]("sessions", WatchOwnAvailabilitySessions, BankSessions.Status, BankSessions.ValidUntil),
		golem.InvalidateRows[Balance]("balances", WatchOwnAvailabilityBalances, Balances.FetchedAt))
	golem.Query(graphql, "viewer", Viewer)
	golem.Query(graphql, "setupStatus", SetupStatus)
	golem.Query(graphql, "mailSettings", ViewMailSettings)
	golem.Query(graphql, "logoSettings", ViewLogoSettings)
	golem.Query(graphql, "descriptorSettings", ViewDescriptorSettings)
}

// DefineGraphQL adds the computed fields of a recurring series: logo, name and
// category of its payee (loaded in batches), and nextExpected, standing, timing and
// priceChangeRecent derived from the series' own last-seen date, frequency and price
// change date.
func (RecurringSeries) DefineGraphQL(graphql *golem.GraphQLModel[RecurringSeries]) {
	golem.BatchedComputedField(graphql, "logo", golem.GraphQLOutput[*MerchantLogoRef](), RecurringSerieses.ID, LoadRecurringSeriesLogos, 100,
		golem.Requires(RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.LastSeen, RecurringSerieses.Frequency))
	golem.ComputedField(graphql, "nextExpected", golem.GraphQLDate().NonNull(), RecurringSeries{}.NextExpected,
		golem.Requires(RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.LastSeen, RecurringSerieses.Frequency))
	golem.ComputedField(graphql, "standing", golem.GraphQLEnum[RecurringStanding]().NonNull(), RecurringSeries{}.Standing,
		golem.Requires(RecurringSerieses.LastSeen, RecurringSerieses.Frequency))
	golem.ComputedField(graphql, "timing", golem.GraphQLEnum[RecurringTiming]().NonNull(), RecurringSeries{}.Timing,
		golem.Requires(RecurringSerieses.LastSeen, RecurringSerieses.Frequency))
	golem.ComputedField(graphql, "priceChangeRecent", golem.GraphQLBoolean().NonNull(), RecurringSeries{}.PriceChangeRecent,
		golem.Requires(RecurringSerieses.PriceChangedOn))
	golem.BatchedComputedField(graphql, "name", golem.GraphQLString().NonNull(), RecurringSerieses.ID, LoadRecurringSeriesNames, 100,
		golem.Requires(RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency))
	golem.BatchedComputedField(graphql, "category", golem.GraphQLOutput[*CategoryRef](), RecurringSerieses.ID, LoadRecurringSeriesCategories, 100,
		golem.Requires(RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.LastSeen, RecurringSerieses.Frequency))
}

// DefineGraphQL adds the computed name and logo of the recurring payee an alert is about,
// loaded in batches from the alert's series.
func (Alert) DefineGraphQL(graphql *golem.GraphQLModel[Alert]) {
	golem.BatchedComputedField(graphql, "name", golem.GraphQLString().NonNull(), Alerts.ID, LoadAlertNames, 100,
		golem.Requires(Alerts.SeriesID))
	golem.BatchedComputedField(graphql, "logo", golem.GraphQLOutput[*MerchantLogoRef](), Alerts.ID, LoadAlertLogos, 100,
		golem.Requires(Alerts.SeriesID))
}

// DefineGraphQL adds the computed fields of an event: payeeName, logo and payeeMerge
// from the payee's identity, recurringOffer (whether it can be marked recurring),
// shownDirection (the direction as seen from the viewed account), and accountName and
// counterAccount for the accounts involved.
func (Event) DefineGraphQL(graphql *golem.GraphQLModel[Event]) {
	golem.BatchedComputedField(graphql, "payeeName", golem.GraphQLString().NonNull(), Events.ID, LoadEventPayeeNames, 100,
		golem.Requires(Events.UserID, Events.PayeeKey, Events.FaceRecordID))
	golem.BatchedComputedField(graphql, "logo", golem.GraphQLOutput[*MerchantLogoRef](), Events.ID, LoadEventLogos, 100,
		golem.Requires(Events.UserID, Events.PayeeKey, Events.FaceRecordID))
	golem.BatchedComputedField(graphql, "payeeMerge", golem.GraphQLOutput[*PayeeMerge](), Events.ID, LoadEventPayeeMerges, 100,
		golem.Requires(Events.UserID, Events.PayeeKey, Events.FaceRecordID))
	golem.BatchedComputedField(graphql, "recurringOffer", golem.GraphQLOutput[RecurringOffer]().NonNull(), Events.ID, LoadEventRecurringOffers, 100,
		golem.Requires(Events.UserID, Events.Kind, Events.Status, Events.PayeeKey, Events.Currency, Events.Date, Events.Amount))
	golem.BatchedComputedField(graphql, "recurring", golem.GraphQLOutput[*EventRecurringLink](), Events.ID, LoadEventRecurringLinks, 100,
		golem.Requires(Events.ID, Events.UserID))
	golem.ComputedField(graphql, "shownDirection", golem.GraphQLOutput[*ShownDirection](), Event{}.ShownDirection,
		golem.Requires(Events.Kind, Events.Direction, Events.AccountID, Events.CounterAccountID))
	golem.BatchedComputedField(graphql, "accountName", golem.GraphQLString().NonNull(), Events.ID, LoadEventAccountNames, 100,
		golem.Requires(Events.UserID, Events.AccountID))
	golem.BatchedComputedField(graphql, "counterAccount", golem.GraphQLOutput[*AccountRef](), Events.ID, LoadEventCounterAccounts, 100,
		golem.Requires(Events.UserID, Events.CounterAccountID))
}

// DefineGraphQL adds the computed accountName of a ledger line's account.
func (Record) DefineGraphQL(graphql *golem.GraphQLModel[Record]) {
	golem.BatchedComputedField(graphql, "accountName", golem.GraphQLString().NonNull(), Records.ID, LoadRecordAccountNames, 100,
		golem.Requires(Records.UserID, Records.AccountID))
}

// DefineGraphQL adds the computed fields of a bank session: its own state, whether it is
// the current connection of its bank (isCurrent), the id of that current session, and
// the bank-level state, validity and state-change times of the current connection.
func (BankSession) DefineGraphQL(graphql *golem.GraphQLModel[BankSession]) {
	golem.ComputedField(graphql, "state", golem.GraphQLEnum[ConnectionState]().NonNull(), BankSession{}.State,
		golem.Requires(BankSessions.Status, BankSessions.ValidUntil))
	golem.BatchedComputedField(graphql, "isCurrent", golem.GraphQLBoolean().NonNull(), BankSessions.ID, LoadBankSessionIsCurrent, 100,
		golem.Requires(BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil))
	golem.BatchedComputedField(graphql, "currentSessionId", golem.GraphQLUUID().NonNull(), BankSessions.ID, LoadBankSessionCurrents, 100,
		golem.Requires(BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil))
	golem.BatchedComputedField(graphql, "bankState", golem.GraphQLEnum[ConnectionState]().NonNull(), BankSessions.ID, LoadBankSessionBankStates, 100,
		golem.Requires(BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil))
	golem.BatchedComputedField(graphql, "bankValidUntil", golem.GraphQLDateTime().NonNull(), BankSessions.ID, LoadBankSessionBankValidUntils, 100,
		golem.Requires(BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil))
	golem.BatchedComputedField(graphql, "bankStateChanges", golem.GraphQLList(golem.GraphQLDateTime().NonNull(), 2).NonNull(), BankSessions.ID, LoadBankSessionBankStateChanges, 100,
		golem.Requires(BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil))
}

// DefineGraphQL adds the computed fields of an account: displayName, ibanTail, the
// recent balanceHistory, whether the balance is only a filler (balanceIsFiller) and a
// short balanceTrace for sparklines.
func (Account) DefineGraphQL(graphql *golem.GraphQLModel[Account]) {
	golem.BatchedComputedField(graphql, "displayName", golem.GraphQLString().NonNull(), Accounts.ID, LoadAccountDisplayNames, 100,
		golem.Requires(Accounts.UserID, Accounts.BankSessionID, Accounts.IBAN, Accounts.Currency, Accounts.AccountType))
	golem.BatchedComputedField(graphql, "ibanTail", golem.GraphQLString().NonNull(), Accounts.ID, LoadAccountIBANTails, 100,
		golem.Requires(Accounts.UserID, Accounts.IBAN))
	golem.BatchedComputedField(graphql, "balanceHistory", golem.GraphQLList(golem.GraphQLObject[Balance]().NonNull(), balanceHistoryDays).NonNull(), Accounts.ID, LoadAccountBalanceHistories, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
	golem.BatchedComputedField(graphql, "latestBalances", golem.GraphQLList(golem.GraphQLObject[Balance]().NonNull(), latestBalanceTypeLimit).NonNull(), Accounts.ID, LoadLatestReportedBalances, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
	golem.BatchedComputedField(graphql, "balanceIsFiller", golem.GraphQLBoolean().NonNull(), Accounts.ID, LoadAccountBalanceIsFiller, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
	golem.BatchedComputedField(graphql, "balanceTrace", golem.GraphQLList(golem.GraphQLObject[Balance]().NonNull(), balanceTracePoints).NonNull(), Accounts.ID, LoadAccountBalanceTraces, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
}
