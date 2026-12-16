package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type AccessToken struct {
	Token     string    `golem:"graphql=token"`
	ExpiresAt time.Time `golem:"graphql=expiresAt"`
}

type CreatedInvite struct {
	Code    string            `golem:"graphql=code"`
	Invite  golem.Row[Invite] `golem:"graphql=invite"`
	Emailed bool              `golem:"graphql=emailed"`
}

type CreatedApiKey struct {
	Key    string            `golem:"graphql=key"`
	ApiKey golem.Row[ApiKey] `golem:"graphql=apiKey"`
}

type BankAuthorization struct {
	AuthorizationURL string `golem:"graphql=authorizationUrl"`
}

type Bank struct {
	Name    string `golem:"graphql=name"`
	Country string `golem:"graphql=country"`
}

type BankCountry struct {
	Code    string `golem:"graphql=code"`
	Default bool   `golem:"graphql=default"`
}

type MonthlySummaryEntry struct {
	Direction Direction     `golem:"graphql=direction"`
	Currency  string        `golem:"graphql=currency"`
	Total     golem.Decimal `golem:"graphql=total"`
	Count     int32         `golem:"graphql=count"`
}

type AttentionKind string

const (
	AttentionConsentExpiring  AttentionKind = "consent_expiring"
	AttentionConsentExpired   AttentionKind = "consent_expired"
	AttentionSyncFailed       AttentionKind = "sync_failed"
	AttentionSyncPartial      AttentionKind = "sync_partial"
	AttentionCurrencyUnusable AttentionKind = "account_currency_unusable"
	AttentionBalanceGap       AttentionKind = "balance_gap"
)

func (AttentionKind) GolemEnum() golem.EnumSpec[AttentionKind] {
	return golem.DefineEnum(
		golem.EnumValue(AttentionConsentExpiring, golem.GraphQLValue("consent_expiring")),
		golem.EnumValue(AttentionConsentExpired, golem.GraphQLValue("consent_expired")),
		golem.EnumValue(AttentionSyncFailed, golem.GraphQLValue("sync_failed")),
		golem.EnumValue(AttentionSyncPartial, golem.GraphQLValue("sync_partial")),
		golem.EnumValue(AttentionCurrencyUnusable, golem.GraphQLValue("account_currency_unusable")),
		golem.EnumValue(AttentionBalanceGap, golem.GraphQLValue("balance_gap")),
	)
}

type SyncAvailabilityState string

const (
	SyncAvailable            SyncAvailabilityState = "available"
	SyncAvailabilityCooldown SyncAvailabilityState = "cooldown"
	SyncNoCredentials        SyncAvailabilityState = "no_credentials"
	SyncNoActiveSession      SyncAvailabilityState = "no_active_session"
	SyncReadOnly             SyncAvailabilityState = "read_only"
	SyncDailyLimitReached    SyncAvailabilityState = "daily_limit_reached"
)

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

type CategoryTotal struct {
	Currency string               `golem:"graphql=currency"`
	Category *golem.Row[Category] `golem:"graphql=category"`
	Total    golem.Decimal        `golem:"graphql=total"`
	Count    int32                `golem:"graphql=count"`
}

type MonthlyTotalsResult struct {
	Year    int32                 `golem:"graphql=year"`
	Month   int32                 `golem:"graphql=month"`
	Entries []MonthlySummaryEntry `golem:"graphql=entries"`
}

type ActivityStart struct {
	Month *golem.Date `golem:"graphql=month"`
}

type MonthlySummaryResult struct {
	Year       int32                 `golem:"graphql=year"`
	Month      int32                 `golem:"graphql=month"`
	Entries    []MonthlySummaryEntry `golem:"graphql=entries"`
	Categories []CategoryTotal       `golem:"graphql=categories"`
}

type CurrencyHolding struct {
	Currency               string        `golem:"graphql=currency"`
	Total                  golem.Decimal `golem:"graphql=total"`
	Accounts               int32         `golem:"graphql=accounts"`
	AccountsWithoutBalance int32         `golem:"graphql=accountsWithoutBalance"`
	OldestAsOf             *golem.Date   `golem:"graphql=oldestAsOf"`
	IsDefault              bool          `golem:"graphql=isDefault"`
}

type BillShortfall struct {
	AccountID   golem.UUID    `golem:"graphql=accountId"`
	AccountName string        `golem:"graphql=accountName"`
	Balance     golem.Decimal `golem:"graphql=balance"`
	Due         golem.Decimal `golem:"graphql=due"`
}

type CurrencyUpcomingBills struct {
	Currency          string          `golem:"graphql=currency"`
	Total             golem.Decimal   `golem:"graphql=total"`
	Count             int32           `golem:"graphql=count"`
	WindowDays        int32           `golem:"graphql=windowDays"`
	Shortfalls        []BillShortfall `golem:"graphql=shortfalls"`
	OmittedShortfalls int32           `golem:"graphql=omittedShortfalls"`
}

type UpcomingBillsResult struct {
	Currencies        []CurrencyUpcomingBills `golem:"graphql=currencies"`
	OmittedCurrencies int32                   `golem:"graphql=omittedCurrencies"`
}

type BalanceTrendPoint struct {
	Date  golem.Date    `golem:"graphql=date"`
	Total golem.Decimal `golem:"graphql=total"`
}

type CurrencyBalanceTrend struct {
	Currency string              `golem:"graphql=currency"`
	Points   []BalanceTrendPoint `golem:"graphql=points"`
}

type PayeeTotal struct {
	Currency string        `golem:"graphql=currency"`
	Total    golem.Decimal `golem:"graphql=total"`
	Count    int32         `golem:"graphql=count"`
}

type UncategorisedPayee struct {
	PayeeKey     *string          `golem:"graphql=payeeKey"`
	Name         string           `golem:"graphql=name"`
	Logo         *MerchantLogoRef `golem:"graphql=logo"`
	PaymentCount int32            `golem:"graphql=paymentCount"`
	Totals       []PayeeTotal     `golem:"graphql=totals"`
	LastBookedOn golem.Date       `golem:"graphql=lastBookedOn"`
}

type SimilarPayee struct {
	PayeeKey     string           `golem:"graphql=payeeKey"`
	Name         string           `golem:"graphql=name"`
	Logo         *MerchantLogoRef `golem:"graphql=logo"`
	Category     *CategoryRef     `golem:"graphql=category"`
	PaymentCount int32            `golem:"graphql=paymentCount"`
}

type AttentionItem struct {
	Kind        AttentionKind           `golem:"graphql=kind"`
	BankSession *golem.Row[BankSession] `golem:"graphql=bankSession"`
	Account     *golem.Row[Account]     `golem:"graphql=account"`
	SyncRun     *golem.Row[SyncRun]     `golem:"graphql=syncRun"`
	Gap         *BalanceGapNotice       `golem:"graphql=gap"`
	At          time.Time               `golem:"graphql=at"`
}

type BalanceGapNotice struct {
	From     golem.Date    `golem:"graphql=from"`
	Amount   golem.Decimal `golem:"graphql=amount"`
	Currency string        `golem:"graphql=currency"`
	Others   int32         `golem:"graphql=others"`
}

type SyncAvailabilityResult struct {
	State        SyncAvailabilityState `golem:"graphql=state"`
	AvailableAt  *time.Time            `golem:"graphql=availableAt"`
	LastSyncedAt *time.Time            `golem:"graphql=lastSyncedAt"`
}

type SetupStatusResult struct {
	NeedsAdmin     bool    `golem:"graphql=needsAdmin"`
	MailConfigured bool    `golem:"graphql=mailConfigured"`
	AuthMode       string  `golem:"graphql=authMode"`
	SignInURL      *string `golem:"graphql=signInUrl"`
	SignOutURL     *string `golem:"graphql=signOutUrl"`
	ProviderName   *string `golem:"graphql=providerName"`
}

type PayeeMerge struct {
	PayeeKey string      `golem:"graphql=payeeKey"`
	Name     string      `golem:"graphql=name"`
	Source   AliasSource `golem:"graphql=source"`
}

type MailSettingsView struct {
	Host        string       `golem:"graphql=host"`
	Port        int32        `golem:"graphql=port"`
	Username    string       `golem:"graphql=username"`
	FromAddress string       `golem:"graphql=fromAddress"`
	Security    MailSecurity `golem:"graphql=security"`
	PasswordSet bool         `golem:"graphql=passwordSet"`
	UpdatedAt   time.Time    `golem:"graphql=updatedAt"`
}

type MerchantLogoRef struct {
	URL     string `golem:"graphql=url"`
	Website string `golem:"graphql=website"`
}

type AccountRef struct {
	ID   golem.UUID `golem:"graphql=id"`
	Name string     `golem:"graphql=name"`
}

type CategoryRef struct {
	ID         golem.UUID    `golem:"graphql=id"`
	Name       string        `golem:"graphql=name"`
	Color      CategoryColor `golem:"graphql=color"`
	BuiltinKey *string       `golem:"graphql=builtinKey"`
}

type LogoSettingsView struct {
	Configured bool `golem:"graphql=configured"`
}

type DescriptorHealth string

const (
	DescriptorHealthy       DescriptorHealth = "ok"
	DescriptorKeyRejected   DescriptorHealth = "key_rejected"
	DescriptorUnreachable   DescriptorHealth = "unreachable"
	DescriptorKeyUnreadable DescriptorHealth = "key_unreadable"
)

func (DescriptorHealth) GolemEnum() golem.EnumSpec[DescriptorHealth] {
	return golem.DefineEnum(
		golem.EnumValue(DescriptorHealthy, golem.GraphQLValue("ok")),
		golem.EnumValue(DescriptorKeyRejected, golem.GraphQLValue("key_rejected")),
		golem.EnumValue(DescriptorUnreachable, golem.GraphQLValue("unreachable")),
		golem.EnumValue(DescriptorKeyUnreadable, golem.GraphQLValue("key_unreadable")),
	)
}

type DescriptorSettingsView struct {
	Configured       bool              `golem:"graphql=configured"`
	Health           *DescriptorHealth `golem:"graphql=health"`
	RemainingLookups *int32            `golem:"graphql=remainingLookups"`
}

type SignUpArgs struct {
	Email      string                   `golem:"graphql=email"`
	Username   string                   `golem:"graphql=username"`
	Password   string                   `golem:"graphql=password"`
	InviteCode golem.InputValue[string] `golem:"graphql=inviteCode"`
}

type LoginArgs struct {
	Username string `golem:"graphql=username"`
	Password string `golem:"graphql=password"`
}

type CreateInviteArgs struct {
	Email         string                  `golem:"graphql=email"`
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

type RevokeInviteArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

type CreateApiKeyArgs struct {
	Name          string                  `golem:"graphql=name"`
	Scope         golem.InputValue[Scope] `golem:"graphql=scope"`
	ExpiresInDays golem.InputValue[int32] `golem:"graphql=expiresInDays"`
}

type RevokeApiKeyArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

type SetBankingCredentialsArgs struct {
	AppID         string `golem:"graphql=appId"`
	PrivateKeyPEM string `golem:"graphql=privateKeyPem"`
}

type StartBankConnectionArgs struct {
	AspspName string `golem:"graphql=aspspName"`
	Country   string `golem:"graphql=country"`
}

type RequestSyncArgs struct {
	BankSessionID golem.InputValue[golem.UUID] `golem:"graphql=bankSessionId"`
}

type RevokeOAuthGrantArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

type BanksArgs struct {
	Country string                   `golem:"graphql=country"`
	Search  golem.InputValue[string] `golem:"graphql=search"`
}

type BankCountriesArgs struct{}

type FlowTotal struct {
	Bucket    *golem.Date   `golem:"graphql=bucket"`
	Direction Direction     `golem:"graphql=direction"`
	Total     golem.Decimal `golem:"graphql=total"`
	Transfer  bool          `golem:"graphql=transfer"`
}

type MonthTotal struct {
	Month    golem.Date     `golem:"graphql=month"`
	Currency string         `golem:"graphql=currency"`
	Spent    *golem.Decimal `golem:"graphql=spent"`
	Received *golem.Decimal `golem:"graphql=received"`
}

type FlowTotalsArgs struct {
	By       FlowBucket                   `golem:"graphql=by"`
	Currency string                       `golem:"graphql=currency"`
	From     golem.Date                   `golem:"graphql=from"`
	To       golem.Date                   `golem:"graphql=to"`
	Account  golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

type CategoryTotalsArgs struct {
	Currency string     `golem:"graphql=currency"`
	From     golem.Date `golem:"graphql=from"`
	To       golem.Date `golem:"graphql=to"`
}

type MonthlySummaryArgs struct {
	Year  int32 `golem:"graphql=year"`
	Month int32 `golem:"graphql=month"`
}

type MonthlyHistoryArgs struct {
	Months golem.InputValue[int32] `golem:"graphql=months"`
}

type ActivityStartArgs struct{}

type HoldingsArgs struct{}

type BalanceTrendArgs struct {
	From    golem.Date                   `golem:"graphql=from"`
	To      golem.Date                   `golem:"graphql=to"`
	Step    FlowBucket                   `golem:"graphql=step"`
	Account golem.InputValue[golem.UUID] `golem:"graphql=account"`
}

type AttentionArgs struct{}

type UpcomingBillsArgs struct{}

type SyncHistoryArgs struct{}

type SyncAvailabilityArgs struct {
	BankSessionID golem.InputValue[golem.UUID] `golem:"graphql=bankSessionId"`
}

type ViewerArgs struct{}

type SetupStatusArgs struct{}

type LogoSettingsArgs struct{}

type LogoFieldArgs struct{}

type PayeeFieldArgs struct{}

type DescriptorSettingsArgs struct{}

type UpdateDescriptorSettingsArgs struct {
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

type SetMerchantWebsiteArgs struct {
	MerchantKey string                   `golem:"graphql=merchantKey"`
	Domain      golem.InputValue[string] `golem:"graphql=domain"`
}

type UpdateLogoSettingsArgs struct {
	APIKey golem.InputValue[string] `golem:"graphql=apiKey"`
}

type MailSettingsArgs struct{}

type SendTestEmailArgs struct{}

type SetMyEmailArgs struct {
	Email string `golem:"graphql=email"`
}

type UpdateMailSettingsArgs struct {
	Host        string                   `golem:"graphql=host"`
	Port        int32                    `golem:"graphql=port"`
	Username    string                   `golem:"graphql=username"`
	Password    golem.InputValue[string] `golem:"graphql=password"`
	FromAddress string                   `golem:"graphql=fromAddress"`
	Security    MailSecurity             `golem:"graphql=security"`
}

type AccountBalanceArgs struct{}

type ChangePasswordArgs struct {
	CurrentPassword string `golem:"graphql=currentPassword"`
	NewPassword     string `golem:"graphql=newPassword"`
}

type CreateCategoryArgs struct {
	Name  string        `golem:"graphql=name"`
	Color CategoryColor `golem:"graphql=color"`
}

type UpdateCategoryArgs struct {
	ID    golem.UUID                      `golem:"graphql=id"`
	Name  golem.InputValue[string]        `golem:"graphql=name"`
	Color golem.InputValue[CategoryColor] `golem:"graphql=color"`
}

type DeleteCategoryArgs struct {
	ID golem.UUID `golem:"graphql=id"`
}

type CategoryScopeInput struct {
	PayeeKey golem.InputValue[string]     `golem:"graphql=payeeKey"`
	EventID  golem.InputValue[golem.UUID] `golem:"graphql=eventId"`
}

type AssignCategoryArgs struct {
	Scope      CategoryScopeInput           `golem:"graphql=scope"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

type AssignCategoryToPayeesArgs struct {
	PayeeKeys  []string                     `golem:"graphql=payeeKeys"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

type UncategorisedPayeesArgs struct{}

type EventsToCheckArgs struct{}

type SimilarPayeesArgs struct {
	PayeeKey   string                       `golem:"graphql=payeeKey"`
	CategoryID golem.InputValue[golem.UUID] `golem:"graphql=categoryId"`
}

type AssignCategoryToSimilarPayeesArgs struct {
	PayeeKey   string     `golem:"graphql=payeeKey"`
	CategoryID golem.UUID `golem:"graphql=categoryId"`
}

type ResetCategoryArgs struct {
	Scope CategoryScopeInput `golem:"graphql=scope"`
}

type MergeRecordsArgs struct {
	RecordID      golem.UUID `golem:"graphql=recordId"`
	OtherRecordID golem.UUID `golem:"graphql=otherRecordId"`
}

type RecordCorrectionArgs struct {
	RecordID golem.UUID `golem:"graphql=recordId"`
}

type MarkMoveArgs struct {
	RecordID       golem.UUID                   `golem:"graphql=recordId"`
	AccountID      golem.InputValue[golem.UUID] `golem:"graphql=accountId"`
	AlwaysForPayee bool                         `golem:"graphql=alwaysForPayee"`
}

type SamePayeeArgs struct {
	PayeeKey string `golem:"graphql=payeeKey"`
	SameAs   string `golem:"graphql=sameAs"`
}

type NotSamePayeeArgs struct {
	PayeeKey string `golem:"graphql=payeeKey"`
}

type MarkRecurringArgs struct {
	EventID   golem.UUID                         `golem:"graphql=eventId"`
	Frequency RecurringFrequency                 `golem:"graphql=frequency"`
	Pricing   golem.InputValue[RecurringPricing] `golem:"graphql=pricing"`
}

type DismissRecurringArgs struct {
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

type RestoreRecurringArgs struct {
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

type RecurringSeriesFieldArgs struct{}

type BankSessionFieldArgs struct{}

type AccountFieldArgs struct{}

type RecurringListArgs struct {
	SeriesID golem.InputValue[golem.UUID] `golem:"graphql=seriesId"`
	PayeeKey golem.InputValue[string]     `golem:"graphql=payeeKey"`
}

type RecurringPaymentsArgs struct {
	SeriesID golem.UUID `golem:"graphql=seriesId"`
}

type RecurringSeriesOfEventArgs struct {
	EventID golem.UUID `golem:"graphql=eventId"`
}

type AlertListArgs struct{}

type MarkAlertsReadArgs struct{}

type DismissAlertArgs struct {
	AlertID golem.UUID `golem:"graphql=alertId"`
}

type NotificationPreferencesArgs struct{}

type UpdateNotificationPreferencesArgs struct {
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

type NotificationPreferencesView struct {
	PriceAlertEmails bool `golem:"graphql=priceAlertEmails"`
}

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

func DefineGraphQL(graphql *golem.GraphQLSchema) {
	golem.Output[AccessToken](graphql, "AccessToken")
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

	golem.Mutation(graphql, "signUp", SignUp)
	golem.Mutation(graphql, "login", Login)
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

func (Alert) DefineGraphQL(graphql *golem.GraphQLModel[Alert]) {
	golem.BatchedComputedField(graphql, "name", golem.GraphQLString().NonNull(), Alerts.ID, LoadAlertNames, 100,
		golem.Requires(Alerts.SeriesID))
	golem.BatchedComputedField(graphql, "logo", golem.GraphQLOutput[*MerchantLogoRef](), Alerts.ID, LoadAlertLogos, 100,
		golem.Requires(Alerts.SeriesID))
}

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

func (Record) DefineGraphQL(graphql *golem.GraphQLModel[Record]) {
	golem.BatchedComputedField(graphql, "accountName", golem.GraphQLString().NonNull(), Records.ID, LoadRecordAccountNames, 100,
		golem.Requires(Records.UserID, Records.AccountID))
}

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
