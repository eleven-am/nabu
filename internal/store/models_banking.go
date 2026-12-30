package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// SessionStatus is the state of a BankSession, the user's consent at a bank.
type SessionStatus string

const (
	// SessionActive is a consent that is usable until its ValidUntil.
	SessionActive SessionStatus = "active"
	// SessionExpired is a consent whose validity ended; the user must reconnect the bank.
	SessionExpired SessionStatus = "expired"
	// SessionRevoked is a consent that sync found the bank reports as ended before its expiry.
	SessionRevoked SessionStatus = "revoked"
	// SessionReplaced is a consent superseded by a newer connection that took over its accounts.
	SessionReplaced SessionStatus = "replaced"
)

// GolemEnum declares the GraphQL values of SessionStatus.
func (SessionStatus) GolemEnum() golem.EnumSpec[SessionStatus] {
	return golem.DefineEnum(
		golem.EnumValue(SessionActive, golem.GraphQLValue("active")),
		golem.EnumValue(SessionExpired, golem.GraphQLValue("expired")),
		golem.EnumValue(SessionRevoked, golem.GraphQLValue("revoked")),
		golem.EnumValue(SessionReplaced, golem.GraphQLValue("replaced")),
	)
}

// Direction says whether money entered or left an account, using the ISO 20022 credit and debit indicators the bank reports. Amounts in nabu are stored as positive magnitudes and Direction carries the sign.
type Direction string

const (
	// DirectionCredit is money arriving in the account.
	DirectionCredit Direction = "CRDT"
	// DirectionDebit is money leaving the account.
	DirectionDebit Direction = "DBIT"
)

// GolemEnum declares the GraphQL values of Direction.
func (Direction) GolemEnum() golem.EnumSpec[Direction] {
	return golem.DefineEnum(golem.EnumValue(DirectionCredit, golem.GraphQLValue("CRDT")), golem.EnumValue(DirectionDebit, golem.GraphQLValue("DBIT")))
}

// opposite returns the other direction: debit for a credit and credit for a debit.
func (direction Direction) opposite() Direction {
	if direction == DirectionDebit {
		return DirectionCredit
	}
	return DirectionDebit
}

// BankingCredential is the installation's Enable Banking application: the app ID and the private key used to sign requests to the bank-connection provider. There is one for the whole installation, set by an admin, and every user's bank connection uses it.
type BankingCredential struct {
	_ struct{} `golem:"model;id=nabu.BankingCredential;table=banking_credentials;graphql=BankingCredential"`

	// ID identifies this banking credential.
	ID golem.UUID `db:"id" golem:"id=nabu.BankingCredential.ID;pk;default=uuid"`
	// AppID is the application identifier issued by Enable Banking.
	AppID string `db:"app_id" golem:"type=varchar(100)"`
	// SealedPrivateKey is the application's private key, encrypted with the server's secret key. It is never readable through the API.
	SealedPrivateKey []byte `db:"sealed_private_key" golem:"internal"`
	// CreatedAt is when this banking credential was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this banking credential was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for BankingCredential.
func (BankingCredential) GolemModel() golem.ModelSpec[BankingCredential] {
	return golem.DefineModel(
		golem.Subscriptions[BankingCredential](),
		golem.GraphQL[BankingCredential](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets admins read the credential row. A read-write admin credential may create or replace it through SetBankingCredentials.
func (BankingCredential) DefinePolicy(rules *golem.Rules[BankingCredential], actor Actor) {
	if !actor.Authenticated || actor.Role != RoleAdmin {
		return
	}
	rules.CanRead(golem.All[BankingCredential]())
	if writable(actor) {
		golem.Within(rules, SetBankingCredentials).CanCreate(golem.All[BankingCredential]())
		golem.Within(rules, SetBankingCredentials).CanUpdate(golem.All[BankingCredential]())
	}
}

// PendingConnection records a bank link that has been started but not yet completed. Its State is the random value sent to the bank and returned on the callback, which ties the callback to the user who started it. It is removed when the callback completes or is abandoned, or purged after it expires.
type PendingConnection struct {
	_ struct{} `golem:"model;id=nabu.PendingConnection;table=pending_connections"`

	// State is the random callback value; it is the primary key.
	State string `db:"state" golem:"id=nabu.PendingConnection.State;pk;type=varchar(64)"`
	// UserID is the user who started the connection.
	UserID golem.UUID `db:"user_id" golem:"immutable"`
	// AspspName is the name of the bank being connected.
	AspspName string `db:"aspsp_name" golem:"immutable;type=varchar(255)"`
	// AspspCountry is the bank's two-letter country code.
	AspspCountry string    `db:"aspsp_country" golem:"immutable;type=varchar(2)"`
	CreatedAt    time.Time `db:"created_at" golem:"default=now;readonly"`
	// ExpiresAt is when the callback is no longer accepted.
	ExpiresAt time.Time `db:"expires_at" golem:"immutable"`
}

// GolemModel exposes no GraphQL operations for PendingConnection.
func (PendingConnection) GolemModel() golem.ModelSpec[PendingConnection] {
	return golem.DefineModel(
		golem.GraphQL[PendingConnection](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets a read-write credential create a pending connection for its own user through StartBankConnection; nothing else is permitted through the API.
func (PendingConnection) DefinePolicy(rules *golem.Rules[PendingConnection], actor Actor) {
	if writable(actor) {
		golem.Within(rules, StartBankConnection).CanCreate(PendingConnections.UserID.Eq(actor.UserID))
	}
}

// BankSession is one consent a user gave at a bank through Enable Banking. It owns the accounts that consent exposed and says how long nabu may read them. Reconnecting a bank creates a new session rather than extending the old one.
type BankSession struct {
	_ struct{} `golem:"model;id=nabu.BankSession;table=bank_sessions;graphql=BankSession"`
	_ struct{} `golem:"index=idx_bank_sessions_user_status(user_id,status)"`

	// ID identifies this bank connection.
	ID golem.UUID `db:"id" golem:"id=nabu.BankSession.ID;pk;default=uuid"`
	// UserID is the user who gave the consent.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// ExternalSessionID is the session identifier at Enable Banking; unique.
	ExternalSessionID string `db:"external_session_id" golem:"unique;internal;immutable;type=varchar(255)"`
	// AspspName is the bank's name.
	AspspName string `db:"aspsp_name" golem:"immutable;type=varchar(255)"`
	// AspspCountry is the bank's two-letter country code.
	AspspCountry string `db:"aspsp_country" golem:"immutable;type=varchar(2)"`
	// Status is the consent's lifecycle state.
	Status SessionStatus `db:"status" golem:"default=active"`
	// ValidUntil is when the consent ends. Revoking a session sets it to the revocation time.
	ValidUntil time.Time `db:"valid_until"`
	// ExpiryWarnedAt is when the operator notice about this consent's coming expiry was queued for the admins, if notifications are on; null until then. The user's own email reminder is tracked separately by a ReminderConsentEnding ReminderLog.
	ExpiryWarnedAt golem.Null[time.Time] `db:"expiry_warned_at" golem:"internal"`
	// UnattendedAccessDay is the day UnattendedAccessCount applies to; null before any unattended access.
	UnattendedAccessDay golem.Null[golem.Date] `db:"unattended_access_day" golem:"internal"`
	// UnattendedAccessCount is how many reads of the bank were made without the user present on UnattendedAccessDay. Banks limit these per day, so the count limits how often a sync may run unattended.
	UnattendedAccessCount int32 `db:"unattended_access_count" golem:"internal;default=0"`
	// CreatedAt is when this bank connection was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this bank connection was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// Accounts are the bank accounts currently attached to this session.
	Accounts []Account `db:"-" golem:"relation=has_many;fields=id;references=bank_session_id"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for BankSession.
func (BankSession) GolemModel() golem.ModelSpec[BankSession] {
	return golem.DefineModel(
		golem.Subscriptions[BankSession](),
		golem.GraphQL[BankSession](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own sessions. Sessions are written only by the connection and sync operations.
func (BankSession) DefinePolicy(rules *golem.Rules[BankSession], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(BankSessions.UserID.Eq(actor.UserID))
}

// Account is one bank account of a user. It outlives the BankSession that exposed it: reconnecting the bank moves the same account onto the new session, found again by AccountKey, so its records and balances stay attached.
//
// AccountKey and ExternalID are each unique per user.
type Account struct {
	_ struct{} `golem:"model;id=nabu.Account;table=accounts;graphql=Account"`
	_ struct{} `golem:"unique=uq_accounts_user_key(user_id,account_key)"`
	_ struct{} `golem:"unique=uq_accounts_user_external(user_id,external_id)"`

	// ID identifies this account.
	ID golem.UUID `db:"id" golem:"id=nabu.Account.ID;pk;default=uuid"`
	// UserID is the user who owns the account.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// BankSessionID is the session the account currently belongs to.
	BankSessionID golem.UUID `db:"bank_session_id"`
	// AccountKey is nabu's stable identity for the account, derived from its IBAN (with the currency when one IBAN holds several), else from OtherID plus a digest of the bank, else from the account's name, type and bank. It is how a reconnect recognises the same account.
	AccountKey string `db:"account_key" golem:"internal;type=varchar(128)"`
	// ExternalID is the account's identifier at the bank provider, used to request its data. It can change when the bank is reconnected.
	ExternalID string `db:"external_id" golem:"internal;type=varchar(255)"`
	// IBAN is the account number; empty for accounts the bank does not identify by IBAN.
	IBAN string `db:"iban" golem:"type=varchar(34)"`
	// Name is the bank's name for the account.
	Name string `db:"name" golem:"type=varchar(255)"`
	// Currency is the account's ISO 4217 currency code.
	Currency string `db:"currency" golem:"type=varchar(3)"`
	// AccountType is the ISO 20022 cash account type the bank reports, such as current or card.
	AccountType string `db:"account_type" golem:"type=varchar(50)"`
	// FetchedSessionID is the session under which the account's transactions were last fetched. When it differs from the current session the next sync is a first fetch with a longer history window; null before any fetch.
	FetchedSessionID golem.Null[golem.UUID] `db:"fetched_session_id" golem:"internal"`
	// OtherID is the bank's non-IBAN account identifier, part of the account's identity when no IBAN exists; empty otherwise.
	OtherID string `db:"other_id" golem:"internal;default=\"\""`
	// CreatedAt is when this account was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this account was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// BankSession is the session the account currently belongs to.
	BankSession *BankSession `db:"-" golem:"relation=belongs_to;fields=bank_session_id;references=id"`
	// Balances are the balance snapshots recorded for the account.
	Balances []Balance `db:"-" golem:"relation=has_many;fields=id;references=account_id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete so clients can react to a removed account, and the GraphQL find operations for Account.
func (Account) GolemModel() golem.ModelSpec[Account] {
	return golem.DefineModel(
		golem.Subscriptions[Account](
			golem.DeleteSnapshot(Accounts.UserID, Accounts.Name, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		),
		golem.GraphQL[Account](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own accounts. Accounts are written only by the connection and sync operations.
func (Account) DefinePolicy(rules *golem.Rules[Account], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Accounts.UserID.Eq(actor.UserID))
}

// Balance is one balance the bank reported for an account: one row per account, balance type and day. A later fetch of the same type and day replaces the amount.
type Balance struct {
	_ struct{} `golem:"model;id=nabu.Balance;table=balances;graphql=Balance"`
	_ struct{} `golem:"unique=uq_balances_account_type_date(account_id,balance_type,as_of)"`

	// ID identifies this balance observation.
	ID golem.UUID `db:"id" golem:"id=nabu.Balance.ID;pk;default=uuid"`
	// UserID is the user who owns the account.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// AccountID is the account the balance belongs to.
	AccountID golem.UUID `db:"account_id" golem:"immutable"`
	// BalanceType is the ISO 20022 balance type code the bank used, such as a closing booked or an interim available balance.
	BalanceType string `db:"balance_type" golem:"immutable;type=varchar(50)"`
	// AsOf is the day the balance is valid for.
	AsOf golem.Date `db:"as_of" golem:"immutable"`
	// Amount is the balance, signed, in Currency.
	Amount golem.Decimal `db:"amount" golem:"type=decimal(18,3)"`
	// Currency is the ISO 4217 currency of Amount.
	Currency string `db:"currency" golem:"type=varchar(3)"`
	// FetchedAt is when nabu read the balance from the bank.
	FetchedAt time.Time `db:"fetched_at"`
	// Account is the account the balance belongs to.
	Account *Account `db:"-" golem:"relation=belongs_to;fields=account_id;references=id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, and the GraphQL find operations for Balance.
func (Balance) GolemModel() golem.ModelSpec[Balance] {
	return golem.DefineModel(
		golem.Subscriptions[Balance](
			golem.DeleteSnapshot(Balances.UserID, Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency, Balances.FetchedAt),
		),
		golem.GraphQL[Balance](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own balances. Balances are written only by the sync operations.
func (Balance) DefinePolicy(rules *golem.Rules[Balance], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Balances.UserID.Eq(actor.UserID))
}
