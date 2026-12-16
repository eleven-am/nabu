package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type User struct {
	_ struct{} `golem:"model;id=nabu.User;table=users;graphql=User"`
	_ struct{} `golem:"unique=uq_users_external_identity(external_issuer,external_subject)"`

	ID                golem.UUID         `db:"id" golem:"id=nabu.User.ID;pk;default=uuid"`
	Username          string             `db:"username" golem:"unique;type=varchar(64)"`
	Email             golem.Null[string] `db:"email" golem:"unique;system;type=varchar(254)"`
	PasswordHash      string             `db:"password_hash" golem:"internal;system;type=varchar(255)"`
	Role              Role               `db:"role" golem:"system;default=member"`
	CredentialVersion int32              `db:"credential_version" golem:"internal;system;default=0"`
	ExternalIssuer    golem.Null[string] `db:"external_issuer" golem:"internal;system;type=varchar(512)"`
	ExternalSubject   golem.Null[string] `db:"external_subject" golem:"internal;system;type=varchar(255)"`
	CreatedAt         time.Time          `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt         time.Time          `db:"updated_at" golem:"updated;readonly"`
}

func (User) GolemModel() golem.ModelSpec[User] {
	return golem.DefineModel(
		golem.GraphQL[User](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (User) DefinePolicy(rules *golem.Rules[User], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Users.ID.Eq(actor.UserID))
	rules.CannotReadFields(golem.All[User](), Users.PasswordHash)
}

type Invite struct {
	_ struct{} `golem:"model;id=nabu.Invite;table=invites;graphql=Invite"`
	_ struct{} `golem:"index=idx_invites_created_by(created_by)"`

	ID             golem.UUID             `db:"id" golem:"id=nabu.Invite.ID;pk;default=uuid"`
	CreatedBy      golem.UUID             `db:"created_by" golem:"internal;immutable"`
	CodeHash       string                 `db:"code_hash" golem:"unique;internal;immutable;type=varchar(64)"`
	Email          golem.Null[string]     `db:"email" golem:"immutable;type=varchar(254)"`
	ExpiresAt      time.Time              `db:"expires_at" golem:"immutable"`
	UsedBy         golem.Null[golem.UUID] `db:"used_by" golem:"system"`
	UsedAt         golem.Null[time.Time]  `db:"used_at" golem:"system"`
	RevokedAt      golem.Null[time.Time]  `db:"revoked_at"`
	FailedAttempts int32                  `db:"failed_attempts" golem:"system;default=0"`
	CreatedAt      time.Time              `db:"created_at" golem:"default=now;readonly"`
}

func (Invite) GolemModel() golem.ModelSpec[Invite] {
	return golem.DefineModel(
		golem.Subscriptions[Invite](),
		golem.GraphQL[Invite](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (Invite) DefinePolicy(rules *golem.Rules[Invite], actor Actor) {
	if !actor.Authenticated || actor.Role != RoleAdmin {
		return
	}
	own := Invites.CreatedBy.Eq(actor.UserID)
	rules.CanRead(own)
	rules.CannotReadFields(golem.All[Invite](), Invites.CodeHash)
	if writable(actor) {
		golem.Within(rules, CreateInvite).CanCreate(own)
		golem.Within(rules, RevokeInvite).CanUpdateFields(own, Invites.RevokedAt)
	}
}

type ApiKey struct {
	_ struct{} `golem:"model;id=nabu.ApiKey;table=api_keys;graphql=ApiKey"`
	_ struct{} `golem:"index=idx_api_keys_user(user_id)"`

	ID        golem.UUID            `db:"id" golem:"id=nabu.ApiKey.ID;pk;default=uuid"`
	UserID    golem.UUID            `db:"user_id" golem:"internal;immutable"`
	Name      string                `db:"name" golem:"immutable;type=varchar(100)"`
	Scope     Scope                 `db:"scope" golem:"immutable"`
	KeyHash   string                `db:"key_hash" golem:"unique;internal;immutable;type=varchar(64)"`
	Prefix    string                `db:"prefix" golem:"immutable;type=varchar(12)"`
	ExpiresAt time.Time             `db:"expires_at" golem:"immutable"`
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
	CreatedAt time.Time             `db:"created_at" golem:"default=now;readonly"`
}

func (ApiKey) GolemModel() golem.ModelSpec[ApiKey] {
	return golem.DefineModel(
		golem.Subscriptions[ApiKey](),
		golem.GraphQL[ApiKey](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (ApiKey) DefinePolicy(rules *golem.Rules[ApiKey], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := ApiKeys.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	rules.CannotReadFields(golem.All[ApiKey](), ApiKeys.KeyHash)
	if writable(actor) {
		golem.Within(rules, CreateApiKey).CanCreate(own)
		golem.Within(rules, RevokeApiKey).CanUpdateFields(own, ApiKeys.RevokedAt)
	}
}
