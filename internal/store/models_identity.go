package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// User is a person who can sign in to nabu. Every other user-owned row points back to a user, and the policies of those rows are scoped to the signed-in user's own ID.
//
// A user signs in either with a username and password or through an external identity provider; external users carry a placeholder password hash that never matches a password. Fields marked as system fields are written only by the server's own operations, never by a client mutation.
type User struct {
	_ struct{} `golem:"model;id=nabu.User;table=users;graphql=User"`
	_ struct{} `golem:"unique=uq_users_external_identity(external_issuer,external_subject)"`

	// ID identifies this user account.
	ID golem.UUID `db:"id" golem:"id=nabu.User.ID;pk;default=uuid"`
	// Username is the sign-in name; unique across users.
	Username string `db:"username" golem:"unique;type=varchar(64)"`
	// Email is the user's address; unique when present and null when none is known. Set at sign-up, by external sign-in only when the provider reports the address as verified, or by the user through SetMyEmail.
	Email golem.Null[string] `db:"email" golem:"unique;system;type=varchar(254)"`
	// PasswordHash is the stored password digest. It is never readable through the API.
	PasswordHash string `db:"password_hash" golem:"internal;system;type=varchar(255)"`
	// Role is the saved account role, with RoleMember as the default.
	Role Role `db:"role" golem:"system;default=member"`
	// CredentialVersion is compared with the version inside a JWT; a token issued under an older version is rejected, so changing it signs the user out everywhere.
	CredentialVersion int32 `db:"credential_version" golem:"internal;system;default=0"`
	// ExternalIssuer is the identity provider that vouches for the user; null for password users. Together with ExternalSubject it is unique.
	ExternalIssuer golem.Null[string] `db:"external_issuer" golem:"internal;system;type=varchar(512)"`
	// ExternalSubject is the user's stable ID at ExternalIssuer; null for password users.
	ExternalSubject golem.Null[string] `db:"external_subject" golem:"internal;system;type=varchar(255)"`
	// CreatedAt is when this user account was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this user account was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel declares the GraphQL find operations for User; users are never created, updated or deleted through generated GraphQL mutations.
func (User) GolemModel() golem.ModelSpec[User] {
	return golem.DefineModel(
		golem.GraphQL[User](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read only their own row, and never read PasswordHash.
func (User) DefinePolicy(rules *golem.Rules[User], actor Actor) {
	if !actor.Authenticated {
		return
	}
	rules.CanRead(Users.ID.Eq(actor.UserID))
	rules.CannotReadFields(golem.All[User](), Users.PasswordHash)
}

// Invite is a one-time code an admin issues so that a new person can sign up. Only the hash of the code is stored; the code itself is shown once at creation.
//
// An invite is open until it is used, revoked or past its expiry.
type Invite struct {
	_ struct{} `golem:"model;id=nabu.Invite;table=invites;graphql=Invite"`
	_ struct{} `golem:"index=idx_invites_created_by(created_by)"`

	// ID identifies this invitation.
	ID golem.UUID `db:"id" golem:"id=nabu.Invite.ID;pk;default=uuid"`
	// CreatedBy is the admin who issued the invite, and the only user who may read or revoke it.
	CreatedBy golem.UUID `db:"created_by" golem:"internal;immutable"`
	// CodeHash is the hex SHA-256 of the invite code, used to match a submitted code. It is never readable through the API.
	CodeHash string `db:"code_hash" golem:"unique;internal;immutable;type=varchar(64)"`
	// Email, when present, restricts the invite to that address and is where the code is mailed; null for an unrestricted invite.
	Email golem.Null[string] `db:"email" golem:"immutable;type=varchar(254)"`
	// ExpiresAt is the instant after which the invite can no longer be redeemed.
	ExpiresAt time.Time `db:"expires_at" golem:"immutable"`
	// UsedBy is the user created by redeeming the invite; null while unused.
	UsedBy golem.Null[golem.UUID] `db:"used_by" golem:"system"`
	// UsedAt is when the invite was redeemed; null while unused.
	UsedAt golem.Null[time.Time] `db:"used_at" golem:"system"`
	// RevokedAt is when the invite was revoked by its admin or locked by too many wrong codes; null while not revoked.
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
	// FailedAttempts counts wrong codes submitted while the invite was open. Reaching the limit revokes the invite and raises an invite-locked alert.
	FailedAttempts int32 `db:"failed_attempts" golem:"system;default=0"`
	// CreatedAt is when this invitation was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for Invite.
func (Invite) GolemModel() golem.ModelSpec[Invite] {
	return golem.DefineModel(
		golem.Subscriptions[Invite](),
		golem.GraphQL[Invite](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy gives admins read access to the invites they created, never exposing CodeHash. A read-write admin credential may create invites and set RevokedAt through CreateInvite and RevokeInvite.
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

// ApiKey is a long-lived credential a user creates for scripts and integrations. Only the hash of the key is stored; the key itself is shown once at creation. A key authenticates as its owner with the scope it was created with, until it expires or is revoked.
type ApiKey struct {
	_ struct{} `golem:"model;id=nabu.ApiKey;table=api_keys;graphql=ApiKey"`
	_ struct{} `golem:"index=idx_api_keys_user(user_id)"`

	// ID identifies this API key.
	ID golem.UUID `db:"id" golem:"id=nabu.ApiKey.ID;pk;default=uuid"`
	// UserID is the user the key authenticates as.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// Name is the label the user gave the key.
	Name string `db:"name" golem:"immutable;type=varchar(100)"`
	// Scope is the highest access the key grants, ScopeRead or ScopeReadWrite.
	Scope Scope `db:"scope" golem:"immutable"`
	// KeyHash is the hex SHA-256 of the key, used to match a presented key. It is never readable through the API.
	KeyHash string `db:"key_hash" golem:"unique;internal;immutable;type=varchar(64)"`
	// Prefix is the leading characters of the key, kept so the user can recognise it in a list.
	Prefix string `db:"prefix" golem:"immutable;type=varchar(12)"`
	// ExpiresAt is the instant after which the key is rejected.
	ExpiresAt time.Time `db:"expires_at" golem:"immutable"`
	// RevokedAt is when the user revoked the key; null while the key is usable.
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
	// CreatedAt is when this API key was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for ApiKey.
func (ApiKey) GolemModel() golem.ModelSpec[ApiKey] {
	return golem.DefineModel(
		golem.Subscriptions[ApiKey](),
		golem.GraphQL[ApiKey](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own keys, never exposing KeyHash. A read-write credential may create keys and set RevokedAt through CreateApiKey and RevokeApiKey.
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
