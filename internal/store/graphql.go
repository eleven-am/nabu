package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// CreatedInvite is the result of createInvite: the raw invite code, shown only this once,
// the stored invite row (without its hash), and whether an invitation email was
// queued.
type CreatedInvite struct {
	Code    string            `golem:"graphql=code"`
	Invite  golem.Row[Invite] `golem:"graphql=invite"`
	Emailed bool              `golem:"graphql=emailed"`
}

// CreatedApiKey is the result of createApiKey: the raw key, shown only this once, and
// the stored key row (without its hash).
type CreatedApiKey struct {
	Key    string            `golem:"graphql=key"`
	ApiKey golem.Row[ApiKey] `golem:"graphql=apiKey"`
}

// BankAuthorization is the result of startBankConnection: the bank URL the user must
// visit to grant access.
type BankAuthorization struct {
	AuthorizationURL string `golem:"graphql=authorizationUrl"`
}

// Bank is a bank of the banking provider's catalogue: its name and country code.
type Bank struct {
	Name    string `golem:"graphql=name"`
	Country string `golem:"graphql=country"`
}

// BankCountry is a country code the catalogue offers banks in; Default marks the
// country the caller most likely wants first.
type BankCountry struct {
	Code    string `golem:"graphql=code"`
	Default bool   `golem:"graphql=default"`
}

// MonthlySummaryEntry is the counted total of one direction (credit received or debit
// spent) in one currency, with the number of events it sums.
type MonthlySummaryEntry struct {
	Direction Direction     `golem:"graphql=direction"`
	Currency  string        `golem:"graphql=currency"`
	Total     golem.Decimal `golem:"graphql=total"`
	Count     int32         `golem:"graphql=count"`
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
	Currency string               `golem:"graphql=currency"`
	Category *golem.Row[Category] `golem:"graphql=category"`
	Total    golem.Decimal        `golem:"graphql=total"`
	Count    int32                `golem:"graphql=count"`
}

// MonthlyTotalsResult is the received and spent totals of one calendar month, per
// currency and direction.
type MonthlyTotalsResult struct {
	Year    int32                 `golem:"graphql=year"`
	Month   int32                 `golem:"graphql=month"`
	Entries []MonthlySummaryEntry `golem:"graphql=entries"`
}

// ActivityStart is the first month in which the caller has counted income or spending;
// Month is nil when there is none.
type ActivityStart struct {
	Month *golem.Date `golem:"graphql=month"`
}

// MonthlySummaryResult is one month's received and spent totals plus the spending
// broken down by category.
type MonthlySummaryResult struct {
	Year       int32                 `golem:"graphql=year"`
	Month      int32                 `golem:"graphql=month"`
	Entries    []MonthlySummaryEntry `golem:"graphql=entries"`
	Categories []CategoryTotal       `golem:"graphql=categories"`
}

// CurrencyHolding is what the caller holds in one currency: the sum of the accounts'
// current balances, how many accounts that covers, how many of them have no usable
// balance, the oldest balance date among them, and whether this is the default
// currency (the largest holding).
type CurrencyHolding struct {
	Currency               string        `golem:"graphql=currency"`
	Total                  golem.Decimal `golem:"graphql=total"`
	Accounts               int32         `golem:"graphql=accounts"`
	AccountsWithoutBalance int32         `golem:"graphql=accountsWithoutBalance"`
	OldestAsOf             *golem.Date   `golem:"graphql=oldestAsOf"`
	IsDefault              bool          `golem:"graphql=isDefault"`
}

// BillShortfall is an account whose current balance is below the bills due from it
// within the window.
type BillShortfall struct {
	AccountID   golem.UUID    `golem:"graphql=accountId"`
	AccountName string        `golem:"graphql=accountName"`
	Balance     golem.Decimal `golem:"graphql=balance"`
	Due         golem.Decimal `golem:"graphql=due"`
}

// CurrencyUpcomingBills sums the recurring payments due in one currency within the next
// WindowDays days, with their count, the accounts that cannot cover them
// (Shortfalls, capped; OmittedShortfalls counts the ones left out).
type CurrencyUpcomingBills struct {
	Currency          string          `golem:"graphql=currency"`
	Total             golem.Decimal   `golem:"graphql=total"`
	Count             int32           `golem:"graphql=count"`
	WindowDays        int32           `golem:"graphql=windowDays"`
	Shortfalls        []BillShortfall `golem:"graphql=shortfalls"`
	OmittedShortfalls int32           `golem:"graphql=omittedShortfalls"`
}

// UpcomingBillsResult is the upcoming bills per currency, capped, with the number of
// currencies left out.
type UpcomingBillsResult struct {
	Currencies        []CurrencyUpcomingBills `golem:"graphql=currencies"`
	OmittedCurrencies int32                   `golem:"graphql=omittedCurrencies"`
}

// BalanceTrendPoint is the total balance across accounts at the end of one step.
type BalanceTrendPoint struct {
	Date  golem.Date    `golem:"graphql=date"`
	Total golem.Decimal `golem:"graphql=total"`
}

// CurrencyBalanceTrend is the balance trend of one currency as one point per step.
type CurrencyBalanceTrend struct {
	Currency string              `golem:"graphql=currency"`
	Points   []BalanceTrendPoint `golem:"graphql=points"`
}

// PayeeTotal is the total paid to a payee in one currency, with the payment count.
type PayeeTotal struct {
	Currency string        `golem:"graphql=currency"`
	Total    golem.Decimal `golem:"graphql=total"`
	Count    int32         `golem:"graphql=count"`
}

// UncategorisedPayee is a payee whose payments have no category: its key (nil for the
// group of payments that have no payee key), display name, logo,
// number of payments, totals per currency and the date of the latest booked payment.
type UncategorisedPayee struct {
	PayeeKey     *string          `golem:"graphql=payeeKey"`
	Name         string           `golem:"graphql=name"`
	Logo         *MerchantLogoRef `golem:"graphql=logo"`
	PaymentCount int32            `golem:"graphql=paymentCount"`
	Totals       []PayeeTotal     `golem:"graphql=totals"`
	LastBookedOn golem.Date       `golem:"graphql=lastBookedOn"`
}

// SimilarPayee is a payee resembling a given one: key, name, logo, current category (nil
// when none) and payment count.
type SimilarPayee struct {
	PayeeKey     string           `golem:"graphql=payeeKey"`
	Name         string           `golem:"graphql=name"`
	Logo         *MerchantLogoRef `golem:"graphql=logo"`
	Category     *CategoryRef     `golem:"graphql=category"`
	PaymentCount int32            `golem:"graphql=paymentCount"`
}

// AttentionItem is one thing needing attention. Kind says which, and exactly one of
// BankSession (consent kinds), SyncRun (sync kinds) or Account (currency and balance
// gap kinds) identifies the subject; Gap details a balance gap; At is the moment the
// issue concerns (expiry, sync finish, account update or gap date).
type AttentionItem struct {
	Kind        AttentionKind           `golem:"graphql=kind"`
	BankSession *golem.Row[BankSession] `golem:"graphql=bankSession"`
	Account     *golem.Row[Account]     `golem:"graphql=account"`
	SyncRun     *golem.Row[SyncRun]     `golem:"graphql=syncRun"`
	Gap         *BalanceGapNotice       `golem:"graphql=gap"`
	At          time.Time               `golem:"graphql=at"`
}

// BalanceGapNotice describes the latest stretch where an account's balance changed by
// more than its booked movements explain: the date it starts, the unexplained
// amount, the currency and how many other gaps exist.
type BalanceGapNotice struct {
	From     golem.Date    `golem:"graphql=from"`
	Amount   golem.Decimal `golem:"graphql=amount"`
	Currency string        `golem:"graphql=currency"`
	Others   int32         `golem:"graphql=others"`
}

// SyncAvailabilityResult says whether a sync may be requested (State), when it
// becomes possible if it is cooling down (AvailableAt) and when the last sync
// finished (LastSyncedAt).
type SyncAvailabilityResult struct {
	State        SyncAvailabilityState `golem:"graphql=state"`
	AvailableAt  *time.Time            `golem:"graphql=availableAt"`
	LastSyncedAt *time.Time            `golem:"graphql=lastSyncedAt"`
}

// SetupStatusResult is what a sign-in screen needs before anyone is signed in: whether
// the first admin must be created, whether mail is configured, the auth mode, and
// the external sign-in and sign-out URLs and provider name when set.
type SetupStatusResult struct {
	NeedsAdmin     bool    `golem:"graphql=needsAdmin"`
	MailConfigured bool    `golem:"graphql=mailConfigured"`
	AuthMode       string  `golem:"graphql=authMode"`
	SignInURL      *string `golem:"graphql=signInUrl"`
	SignOutURL     *string `golem:"graphql=signOutUrl"`
	ProviderName   *string `golem:"graphql=providerName"`
}

// PayeeMerge says an event's payee was merged into another payee: the key and name of
// the payee it was merged under and where the merge came from (AliasSource: none, website or user).
type PayeeMerge struct {
	PayeeKey string      `golem:"graphql=payeeKey"`
	Name     string      `golem:"graphql=name"`
	Source   AliasSource `golem:"graphql=source"`
}

// MailSettingsView is the mail server configuration as shown to an administrator. The
// password is never returned; PasswordSet says whether one is stored.
type MailSettingsView struct {
	Host        string       `golem:"graphql=host"`
	Port        int32        `golem:"graphql=port"`
	Username    string       `golem:"graphql=username"`
	FromAddress string       `golem:"graphql=fromAddress"`
	Security    MailSecurity `golem:"graphql=security"`
	PasswordSet bool         `golem:"graphql=passwordSet"`
	UpdatedAt   time.Time    `golem:"graphql=updatedAt"`
}

// MerchantLogoRef points at a stored merchant logo: the URL serving it and the
// merchant's website domain.
type MerchantLogoRef struct {
	URL     string `golem:"graphql=url"`
	Website string `golem:"graphql=website"`
}

// AccountRef is an account's id and display name.
type AccountRef struct {
	ID   golem.UUID `golem:"graphql=id"`
	Name string     `golem:"graphql=name"`
}

// CategoryRef is a category's id, name and colour, and its built-in key when the
// category is one of the built-ins.
type CategoryRef struct {
	ID         golem.UUID    `golem:"graphql=id"`
	Name       string        `golem:"graphql=name"`
	Color      CategoryColor `golem:"graphql=color"`
	BuiltinKey *string       `golem:"graphql=builtinKey"`
}

// LogoSettingsView says whether a logo provider API key is configured.
type LogoSettingsView struct {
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
	Configured       bool              `golem:"graphql=configured"`
	Health           *DescriptorHealth `golem:"graphql=health"`
	RemainingLookups *int32            `golem:"graphql=remainingLookups"`
}

// CreateInviteArgs are the invitee's email and an optional lifetime in days.
type CreateInviteArgs struct {
	Email         string                  `golem:"graphql=email"`
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

// RevokeInviteArgs name the invite to revoke.
type RevokeInviteArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

// CreateApiKeyArgs are the key's name and optional scope (default read) and lifetime in
// days.
type CreateApiKeyArgs struct {
	Name          string                  `golem:"graphql=name"`
	Scope         golem.InputValue[Scope] `golem:"graphql=scope"`
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

// RevokeApiKeyArgs name the API key to revoke.
type RevokeApiKeyArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

// SetBankingCredentialsArgs are the banking provider application id and its PEM
// encoded RSA private key.
type SetBankingCredentialsArgs struct {
	AppID         string `golem:"graphql=appId"`
	PrivateKeyPEM string `golem:"graphql=privateKeyPem"`
}

// StartBankConnectionArgs name the bank and its country to connect.
type StartBankConnectionArgs struct {
	AspspName string `golem:"graphql=aspspName"`
	Country   string `golem:"graphql=country"`
}

// RequestSyncArgs optionally limit a sync to one bank session; without it all of the
// caller's connections are synced.
type RequestSyncArgs struct {
	BankSessionID golem.InputValue[golem.UUID] `golem:"graphql=bankSessionId"`
}

// RevokeOAuthGrantArgs name the OAuth grant to revoke.
type RevokeOAuthGrantArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

// BanksArgs select the banks of a country, optionally filtered by a name search.
type BanksArgs struct {
	Country string                   `golem:"graphql=country"`
	Search  golem.InputValue[string] `golem:"graphql=search"`
}

// BankCountriesArgs is the (empty) argument set of the bankCountries query.
type BankCountriesArgs struct{}

// FlowTotal is the counted money moved in one direction, optionally within one date
// bucket. Transfer marks totals of moves between the caller's own accounts, which
// are only reported when viewing a single account.
type FlowTotal struct {
	Bucket    *golem.Date   `golem:"graphql=bucket"`
	Direction Direction     `golem:"graphql=direction"`
	Total     golem.Decimal `golem:"graphql=total"`
	Transfer  bool          `golem:"graphql=transfer"`
}

// MonthTotal is one currency's totals for one month: Spent and Received, each nil
// when the direction was filtered out.
type MonthTotal struct {
	Month    golem.Date     `golem:"graphql=month"`
	Currency string         `golem:"graphql=currency"`
	Spent    *golem.Decimal `golem:"graphql=spent"`
	Received *golem.Decimal `golem:"graphql=received"`
}

// FlowTotalsArgs select the totals: the bucket size, the currency, the inclusive date
// range and optionally one account.
type FlowTotalsArgs struct {
	By       FlowBucket                   `golem:"graphql=by"`
	Currency string                       `golem:"graphql=currency"`
	From     golem.Date                   `golem:"graphql=from"`
	To       golem.Date                   `golem:"graphql=to"`
	Account  golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

// CategoryTotalsArgs select the currency and inclusive date range of the spending
// breakdown.
type CategoryTotalsArgs struct {
	Currency string     `golem:"graphql=currency"`
	From     golem.Date `golem:"graphql=from"`
	To       golem.Date `golem:"graphql=to"`
}

// MonthlySummaryArgs name the calendar month to summarise.
type MonthlySummaryArgs struct {
	Year  int32 `golem:"graphql=year"`
	Month int32 `golem:"graphql=month"`
}

// MonthlyHistoryArgs optionally set how many months to return (1 to 24, default 12).
type MonthlyHistoryArgs struct {
	Months golem.InputValue[int32] `golem:"graphql=months"`
}

// ActivityStartArgs is the (empty) argument set of the activityStart query.
type ActivityStartArgs struct{}

// HoldingsArgs is the (empty) argument set of the holdings query.
type HoldingsArgs struct{}

// BalanceTrendArgs select the trend: the inclusive date range, the step (day, week or
// month) and optionally one account.
type BalanceTrendArgs struct {
	From    golem.Date                   `golem:"graphql=from"`
	To      golem.Date                   `golem:"graphql=to"`
	Step    FlowBucket                   `golem:"graphql=step"`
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
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

// SetMerchantWebsiteArgs name a merchant and its website domain; omitting the domain
// clears the user's choice.
type SetMerchantWebsiteArgs struct {
	MerchantKey string                   `golem:"graphql=merchantKey"`
	Domain      golem.InputValue[string] `golem:"graphql=domain"`
}

// UpdateLogoSettingsArgs carry the new logo provider key; null removes it.
type UpdateLogoSettingsArgs struct {
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

// MailSettingsArgs is the (empty) argument set of the mailSettings query.
type MailSettingsArgs struct{}

// SendTestEmailArgs is the (empty) argument set of the sendTestEmail mutation.
type SendTestEmailArgs struct{}

// SetMyEmailArgs carry the caller's new email address.
type SetMyEmailArgs struct {
	Email string `golem:"graphql=email"`
}

// UpdateMailSettingsArgs are the mail server host, port, username, optional password
// (omitted keeps it, null or empty clears it), from address and connection security.
type UpdateMailSettingsArgs struct {
	Host        string                   `golem:"graphql=host"`
	Port        int32                    `golem:"graphql=port"`
	Username    string                   `golem:"graphql=username"`
	Password    golem.InputValue[string] `golem:"graphql=password"`
	FromAddress string                   `golem:"graphql=fromAddress"`
	Security    MailSecurity             `golem:"graphql=security"`
}

// AccountBalanceArgs is the (empty) argument set of the computed account balance
// fields.
type AccountBalanceArgs struct{}

// ChangePasswordArgs are the caller's current and new passwords.
type ChangePasswordArgs struct {
	CurrentPassword string `golem:"graphql=currentPassword"`
	NewPassword     string `golem:"graphql=newPassword"`
}

// CreateCategoryArgs are the new category's name and colour.
type CreateCategoryArgs struct {
	Name  string        `golem:"graphql=name"`
	Color CategoryColor `golem:"graphql=color"`
}

// UpdateCategoryArgs name the category and the optional new name and colour; a null
// value is refused.
type UpdateCategoryArgs struct {
	ID    golem.UUID                      `golem:"graphql=id"`
	Name  golem.InputValue[string]        `golem:"graphql=name"`
	Color golem.InputValue[CategoryColor] `golem:"graphql=color"`
}

// DeleteCategoryArgs name the category to delete.
type DeleteCategoryArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

// CategoryScopeInput says what a category change applies to: exactly one of a payee
// (by key) or a single event.
type CategoryScopeInput struct {
	PayeeKey golem.InputValue[string]     `golem:"graphql=payeeKey"`
	EventID  golem.InputValue[golem.UUID] `golem:"graphql=eventId"`
}

// AssignCategoryArgs are the scope and the category to assign; for one event, no
// category leaves the event uncategorised.
type AssignCategoryArgs struct {
	Scope      CategoryScopeInput           `golem:"graphql=scope"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// AssignCategoryToPayeesArgs list up to 50 payee keys to file under one category.
type AssignCategoryToPayeesArgs struct {
	PayeeKeys  []string                     `golem:"graphql=payeeKeys"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// UncategorisedPayeesArgs is the (empty) argument set of the uncategorisedPayees list.
type UncategorisedPayeesArgs struct{}

// EventsToCheckArgs is the (empty) argument set of the eventsToCheck list.
type EventsToCheckArgs struct{}

// SimilarPayeesArgs name a payee and optionally a category; payees already in that
// category are left out.
type SimilarPayeesArgs struct {
	PayeeKey   string                       `golem:"graphql=payeeKey"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

// AssignCategoryToSimilarPayeesArgs name a payee and the category to file all of its
// similar payees under.
type AssignCategoryToSimilarPayeesArgs struct {
	PayeeKey   string     `golem:"graphql=payeeKey"`
	CategoryID golem.UUID `golem:"graphql=categoryId"`
}

// ResetCategoryArgs give the scope whose category choice is forgotten.
type ResetCategoryArgs struct {
	Scope CategoryScopeInput `golem:"graphql=scope"`
}

// MergeRecordsArgs name two ledger lines to treat as one event.
type MergeRecordsArgs struct {
	RecordID      golem.UUID `golem:"graphql=recordId"`
	OtherRecordID golem.UUID `golem:"graphql=otherRecordId"`
}

// RecordCorrectionArgs name the ledger line a correction applies to.
type RecordCorrectionArgs struct {
	RecordID golem.UUID `golem:"graphql=recordId"`
}

// MarkMoveArgs name the line to mark as a move between the caller's own accounts,
// optionally the other account, and whether to remember this payee as an own-account
// payee so its future lines are treated as moves.
type MarkMoveArgs struct {
	RecordID       golem.UUID                   `golem:"graphql=recordId"`
	AccountID      golem.InputValue[golem.UUID] `golem:"graphql=accountId"`
	AlwaysForPayee bool                         `golem:"graphql=alwaysForPayee"`
}

// SamePayeeArgs name a payee and the payee it is the same as.
type SamePayeeArgs struct {
	PayeeKey string `golem:"graphql=payeeKey"`
	SameAs   string `golem:"graphql=sameAs"`
}

// NotSamePayeeArgs name the payee that must not be merged into another.
type NotSamePayeeArgs struct {
	PayeeKey string `golem:"graphql=payeeKey"`
}

// MarkRecurringArgs name the purchase to mark as recurring, its frequency and
// optionally its pricing.
type MarkRecurringArgs struct {
	EventID   golem.UUID                         `golem:"graphql=eventId"`
	Frequency RecurringFrequency                 `golem:"graphql=frequency"`
	Pricing   golem.InputValue[RecurringPricing] `golem:"graphql=pricing"`
}

// DismissRecurringArgs name the recurring series to dismiss.
type DismissRecurringArgs struct {
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

// RestoreRecurringArgs name the recurring series to restore.
type RestoreRecurringArgs struct {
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
	SeriesID golem.InputValue[golem.UUID] `golem:"graphql=seriesId"`
	PayeeKey golem.InputValue[string]     `golem:"graphql=payeeKey"`
}

// RecurringPaymentsArgs name the series whose payments are listed.
type RecurringPaymentsArgs struct {
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

// RecurringSeriesOfEventArgs name the event whose recurring series is looked up.
type RecurringSeriesOfEventArgs struct {
	EventID golem.UUID `golem:"graphql=eventId"`
}

// AlertListArgs is the (empty) argument set of the alert list.
type AlertListArgs struct{}

// MarkAlertsReadArgs is the (empty) argument set of the markAlertsRead mutation.
type MarkAlertsReadArgs struct{}

// DismissAlertArgs name the alert to dismiss.
type DismissAlertArgs struct {
	AlertID golem.UUID `golem:"graphql=alertId"`
}

// NotificationPreferencesArgs is the (empty) argument set of the notificationPreferences
// query.
type NotificationPreferencesArgs struct{}

// UpdateNotificationPreferencesArgs set whether price alert emails are sent.
type UpdateNotificationPreferencesArgs struct {
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

// NotificationPreferencesView is the caller's notification choices.
type NotificationPreferencesView struct {
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

// TransactionFeedArgs filter the transaction feed; all given filters apply together.
// Account: events with a line on the account. Direction: debit or credit. From and To:
// inclusive date range. Min and Max: amount range. Text: case-insensitive match on
// the bank's names and remittance text and on payee names. Category: a category id,
// or none for uncategorised. Payee: a payee key or name. Event: one event id.
type TransactionFeedArgs struct {
	Account   golem.InputValue[golem.UUID]    `golem:"graphql=account"`
	Direction golem.InputValue[Direction]     `golem:"graphql=direction"`
	From      golem.InputValue[golem.Date]    `golem:"graphql=from"`
	To        golem.InputValue[golem.Date]    `golem:"graphql=to"`
	Min       golem.InputValue[golem.Decimal] `golem:"graphql=min"`
	Max       golem.InputValue[golem.Decimal] `golem:"graphql=max"`
	Text      golem.InputValue[string]        `golem:"graphql=text"`
	Category  golem.InputValue[string]        `golem:"graphql=category"`
	Payee     golem.InputValue[string]        `golem:"graphql=payee"`
	Event     golem.InputValue[golem.UUID]    `golem:"graphql=event"`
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
	golem.BatchedComputedField(graphql, "balanceIsFiller", golem.GraphQLBoolean().NonNull(), Accounts.ID, LoadAccountBalanceIsFiller, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
	golem.BatchedComputedField(graphql, "balanceTrace", golem.GraphQLList(golem.GraphQLObject[Balance]().NonNull(), balanceTracePoints).NonNull(), Accounts.ID, LoadAccountBalanceTraces, 100,
		golem.Requires(Accounts.ID, Accounts.UserID))
}
