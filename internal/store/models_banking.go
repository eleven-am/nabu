package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type SessionStatus string

const (
	SessionActive   SessionStatus = "active"
	SessionExpired  SessionStatus = "expired"
	SessionRevoked  SessionStatus = "revoked"
	SessionReplaced SessionStatus = "replaced"
)

func (SessionStatus) GolemEnum() golem.EnumSpec[SessionStatus] {
	return golem.DefineEnum(
		golem.EnumValue(SessionActive, golem.GraphQLValue("active")),
		golem.EnumValue(SessionExpired, golem.GraphQLValue("expired")),
		golem.EnumValue(SessionRevoked, golem.GraphQLValue("revoked")),
		golem.EnumValue(SessionReplaced, golem.GraphQLValue("replaced")),
	)
}

type Direction string

const (
	DirectionCredit Direction = "CRDT"
	DirectionDebit  Direction = "DBIT"
)

func (Direction) GolemEnum() golem.EnumSpec[Direction] {
	return golem.DefineEnum(golem.EnumValue(DirectionCredit, golem.GraphQLValue("CRDT")), golem.EnumValue(DirectionDebit, golem.GraphQLValue("DBIT")))
}

func (direction Direction) opposite() Direction {
	if direction == DirectionDebit {
		return DirectionCredit
	}
	return DirectionDebit
}

type BankingCredential struct {
	_ struct{} `golem:"model;id=nabu.BankingCredential;table=banking_credentials;graphql=BankingCredential"`

	ID               golem.UUID `db:"id" golem:"id=nabu.BankingCredential.ID;pk;default=uuid"`
	AppID            string     `db:"app_id" golem:"type=varchar(100)"`
	SealedPrivateKey []byte     `db:"sealed_private_key" golem:"internal"`
	CreatedAt        time.Time  `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt        time.Time  `db:"updated_at" golem:"updated;readonly"`
}

func (BankingCredential) GolemModel() golem.ModelSpec[BankingCredential] {
	return golem.DefineModel(
		golem.Subscriptions[BankingCredential](),
		golem.GraphQL[BankingCredential](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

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

type PendingConnection struct {
	_ struct{} `golem:"model;id=nabu.PendingConnection;table=pending_connections"`

	State        string     `db:"state" golem:"id=nabu.PendingConnection.State;pk;type=varchar(64)"`
	UserID       golem.UUID `db:"user_id" golem:"immutable"`
	AspspName    string     `db:"aspsp_name" golem:"immutable;type=varchar(255)"`
	AspspCountry string     `db:"aspsp_country" golem:"immutable;type=varchar(2)"`
	CreatedAt    time.Time  `db:"created_at" golem:"default=now;readonly"`
	ExpiresAt    time.Time  `db:"expires_at" golem:"immutable"`
}

func (PendingConnection) GolemModel() golem.ModelSpec[PendingConnection] {
	return golem.DefineModel(
		golem.GraphQL[PendingConnection](golem.GraphQLOperations()),
	)
}

func (PendingConnection) DefinePolicy(rules *golem.Rules[PendingConnection], actor Actor) {
	if writable(actor) {
		golem.Within(rules, StartBankConnection).CanCreate(PendingConnections.UserID.Eq(actor.UserID))
	}
}

type BankSession struct {
	_ struct{} `golem:"model;id=nabu.BankSession;table=bank_sessions;graphql=BankSession"`
	_ struct{} `golem:"index=idx_bank_sessions_user_status(user_id,status)"`

	ID                    golem.UUID             `db:"id" golem:"id=nabu.BankSession.ID;pk;default=uuid"`
	UserID                golem.UUID             `db:"user_id" golem:"internal;immutable"`
	ExternalSessionID     string                 `db:"external_session_id" golem:"unique;internal;immutable;type=varchar(255)"`
	AspspName             string                 `db:"aspsp_name" golem:"immutable;type=varchar(255)"`
	AspspCountry          string                 `db:"aspsp_country" golem:"immutable;type=varchar(2)"`
	Status                SessionStatus          `db:"status" golem:"default=active"`
	ValidUntil            time.Time              `db:"valid_until"`
	ExpiryWarnedAt        golem.Null[time.Time]  `db:"expiry_warned_at" golem:"internal"`
	UnattendedAccessDay   golem.Null[golem.Date] `db:"unattended_access_day" golem:"internal"`
	UnattendedAccessCount int32                  `db:"unattended_access_count" golem:"internal;default=0"`
	CreatedAt             time.Time              `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt             time.Time              `db:"updated_at" golem:"updated;readonly"`
	Accounts              []Account              `db:"-" golem:"relation=has_many;fields=id;references=bank_session_id"`
}

func (BankSession) GolemModel() golem.ModelSpec[BankSession] {
	return golem.DefineModel(
		golem.Subscriptions[BankSession](),
		golem.GraphQL[BankSession](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (BankSession) DefinePolicy(rules *golem.Rules[BankSession], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(BankSessions.UserID.Eq(actor.UserID))
}

type Account struct {
	_ struct{} `golem:"model;id=nabu.Account;table=accounts;graphql=Account"`
	_ struct{} `golem:"unique=uq_accounts_user_key(user_id,account_key)"`
	_ struct{} `golem:"unique=uq_accounts_user_external(user_id,external_id)"`

	ID               golem.UUID             `db:"id" golem:"id=nabu.Account.ID;pk;default=uuid"`
	UserID           golem.UUID             `db:"user_id" golem:"internal;immutable"`
	BankSessionID    golem.UUID             `db:"bank_session_id"`
	AccountKey       string                 `db:"account_key" golem:"internal;type=varchar(128)"`
	ExternalID       string                 `db:"external_id" golem:"internal;type=varchar(255)"`
	IBAN             string                 `db:"iban" golem:"type=varchar(34)"`
	Name             string                 `db:"name" golem:"type=varchar(255)"`
	Currency         string                 `db:"currency" golem:"type=varchar(3)"`
	AccountType      string                 `db:"account_type" golem:"type=varchar(50)"`
	FetchedSessionID golem.Null[golem.UUID] `db:"fetched_session_id" golem:"internal"`
	OtherID          string                 `db:"other_id" golem:"internal;default=\"\""`
	CreatedAt        time.Time              `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt        time.Time              `db:"updated_at" golem:"updated;readonly"`
	BankSession      *BankSession           `db:"-" golem:"relation=belongs_to;fields=bank_session_id;references=id"`
	Balances         []Balance              `db:"-" golem:"relation=has_many;fields=id;references=account_id"`
}

func (Account) GolemModel() golem.ModelSpec[Account] {
	return golem.DefineModel(
		golem.Subscriptions[Account](
			golem.DeleteSnapshot(Accounts.UserID, Accounts.Name, Accounts.IBAN, Accounts.BankSessionID, Accounts.Currency, Accounts.AccountType),
		),
		golem.GraphQL[Account](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (Account) DefinePolicy(rules *golem.Rules[Account], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Accounts.UserID.Eq(actor.UserID))
}

type Balance struct {
	_ struct{} `golem:"model;id=nabu.Balance;table=balances;graphql=Balance"`
	_ struct{} `golem:"unique=uq_balances_account_type_date(account_id,balance_type,as_of)"`

	ID          golem.UUID    `db:"id" golem:"id=nabu.Balance.ID;pk;default=uuid"`
	UserID      golem.UUID    `db:"user_id" golem:"internal;immutable"`
	AccountID   golem.UUID    `db:"account_id" golem:"immutable"`
	BalanceType string        `db:"balance_type" golem:"immutable;type=varchar(50)"`
	AsOf        golem.Date    `db:"as_of" golem:"immutable"`
	Amount      golem.Decimal `db:"amount" golem:"type=decimal(18,3)"`
	Currency    string        `db:"currency" golem:"type=varchar(3)"`
	FetchedAt   time.Time     `db:"fetched_at"`
	Account     *Account      `db:"-" golem:"relation=belongs_to;fields=account_id;references=id"`
}

func (Balance) GolemModel() golem.ModelSpec[Balance] {
	return golem.DefineModel(
		golem.Subscriptions[Balance](
			golem.DeleteSnapshot(Balances.UserID, Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency, Balances.FetchedAt),
		),
		golem.GraphQL[Balance](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (Balance) DefinePolicy(rules *golem.Rules[Balance], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Balances.UserID.Eq(actor.UserID))
}
