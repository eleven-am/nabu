package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// OAuthClientKind says how an OAuth client became known to nabu.
type OAuthClientKind string

const (
	// OAuthClientDCR is a client that registered itself through dynamic client registration.
	OAuthClientDCR OAuthClientKind = "dcr"
	// OAuthClientCIMD is a client identified by a client ID metadata document URL; its stored name and redirect URIs are a cache of that document and expire.
	OAuthClientCIMD OAuthClientKind = "cimd"
)

// GolemEnum declares the GraphQL values of OAuthClientKind.
func (OAuthClientKind) GolemEnum() golem.EnumSpec[OAuthClientKind] {
	return golem.DefineEnum(golem.EnumValue(OAuthClientDCR, golem.GraphQLValue("dcr")), golem.EnumValue(OAuthClientCIMD, golem.GraphQLValue("cimd")))
}

// OAuthCodeStatus is the stage of an OAuthCode row in the authorization flow.
type OAuthCodeStatus string

const (
	// OAuthCodePending is an authorization request waiting for the user to approve or deny it; it has no user yet.
	OAuthCodePending OAuthCodeStatus = "pending"
	// OAuthCodeIssued is an approved request whose one-time authorization code can be exchanged for tokens.
	OAuthCodeIssued OAuthCodeStatus = "issued"
)

// GolemEnum declares the GraphQL values of OAuthCodeStatus.
func (OAuthCodeStatus) GolemEnum() golem.EnumSpec[OAuthCodeStatus] {
	return golem.DefineEnum(golem.EnumValue(OAuthCodePending, golem.GraphQLValue("pending")), golem.EnumValue(OAuthCodeIssued, golem.GraphQLValue("issued")))
}

// OAuthTokenKind distinguishes the two tokens an OAuth grant issues.
type OAuthTokenKind string

const (
	// OAuthTokenAccess is the short-lived token presented to the MCP endpoint.
	OAuthTokenAccess OAuthTokenKind = "access"
	// OAuthTokenRefresh is the longer-lived token exchanged for a new access and refresh pair.
	OAuthTokenRefresh OAuthTokenKind = "refresh"
)

// GolemEnum declares the GraphQL values of OAuthTokenKind.
func (OAuthTokenKind) GolemEnum() golem.EnumSpec[OAuthTokenKind] {
	return golem.DefineEnum(golem.EnumValue(OAuthTokenAccess, golem.GraphQLValue("access")), golem.EnumValue(OAuthTokenRefresh, golem.GraphQLValue("refresh")))
}

// OAuthClient is an application that asks users to authorize access to their nabu data over OAuth. Clients are shared by all users and are managed only by the server's OAuth operations; no client or user can read or write them through the API.
type OAuthClient struct {
	_ struct{} `golem:"model;id=nabu.OAuthClient;table=oauth_clients"`

	ID golem.UUID `db:"id" golem:"id=nabu.OAuthClient.ID;pk;default=uuid"`
	// ClientID is the identifier the application presents; unique. For a CIMD client it is the metadata document URL.
	ClientID string `db:"client_id" golem:"unique;type=varchar(2048)"`
	// Kind is how the client registered.
	Kind OAuthClientKind `db:"kind"`
	// ClientName is the name shown to the user on the consent screen.
	ClientName string `db:"client_name" golem:"type=varchar(100)"`
	// RedirectURIs are the only addresses authorization responses may be sent to.
	RedirectURIs golem.List[string] `db:"redirect_uris"`
	// MetadataExpiresAt is when the cached metadata document must be fetched again; null for a DCR client.
	MetadataExpiresAt golem.Null[time.Time] `db:"metadata_expires_at"`
	// CreatedAt is when the client was first seen.
	CreatedAt time.Time `db:"created_at" golem:"default=now;immutable"`
}

// GolemModel exposes no GraphQL operations for OAuthClient.
func (OAuthClient) GolemModel() golem.ModelSpec[OAuthClient] {
	return golem.DefineModel(
		golem.GraphQL[OAuthClient](golem.GraphQLOperations()),
	)
}

// DefinePolicy grants no access: OAuthClient rows are reached only through the server's own operations.
func (OAuthClient) DefinePolicy(*golem.Rules[OAuthClient], Actor) {}

// OAuthGrant is a user's standing consent for one OAuth client, unique per user and client. Its tokens are issued under it, and revoking the grant revokes them. A user can see their grants and revoke them.
type OAuthGrant struct {
	_ struct{} `golem:"model;id=nabu.OAuthGrant;table=oauth_grants;graphql=OauthGrant"`
	_ struct{} `golem:"unique=uq_oauth_grants_user_client(user_id,client_id)"`

	// ID identifies the grant; tokens reference it.
	ID golem.UUID `db:"id" golem:"id=nabu.OAuthGrant.ID;pk;default=uuid"`
	// UserID is the user who gave the consent.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// ClientID is the OAuthClient.ClientID the consent was given to.
	ClientID string `db:"client_id" golem:"internal;immutable;type=varchar(2048)"`
	// ClientName is the client's name as the user saw it when consenting.
	ClientName string `db:"client_name" golem:"immutable;type=varchar(100)"`
	// Scope is the most access any token under this grant may carry.
	Scope Scope `db:"scope"`
	// CreatedAt is when the user first consented.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// LastUsedAt is when a token under the grant last authenticated a request; null if never.
	LastUsedAt golem.Null[time.Time] `db:"last_used_at"`
	// RevokedAt is when the grant was revoked; null while it is live.
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
}

// GolemModel declares live subscriptions and the GraphQL find operations for OAuthGrant.
func (OAuthGrant) GolemModel() golem.ModelSpec[OAuthGrant] {
	return golem.DefineModel(
		golem.Subscriptions[OAuthGrant](),
		golem.GraphQL[OAuthGrant](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own grants. A read-write credential may set RevokedAt through RevokeOAuthGrant.
func (OAuthGrant) DefinePolicy(rules *golem.Rules[OAuthGrant], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := OAuthGrants.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, RevokeOAuthGrant).CanUpdateFields(own, OAuthGrants.RevokedAt)
	}
}

// OAuthCode is one step of the authorization-code flow with PKCE. It starts as a pending authorization request, keyed by an unguessable handle that is passed through the consent page, and becomes an issued, single-use code once the user approves. A denied request is deleted, and rows past their expiry are purged.
type OAuthCode struct {
	_ struct{} `golem:"model;id=nabu.OAuthCode;table=oauth_codes"`

	// ID identifies the row.
	ID golem.UUID `db:"id" golem:"id=nabu.OAuthCode.ID;pk;default=uuid"`
	// Status is whether the row is still awaiting consent or has been issued as a code.
	Status OAuthCodeStatus `db:"status"`
	// SecretHash is the hash of the handle or code handed out; the raw value is never stored.
	SecretHash string `db:"secret_hash" golem:"unique;internal;type=varchar(64)"`
	// UserID is the user who approved the request; null while pending.
	UserID golem.Null[golem.UUID] `db:"user_id"`
	// ClientID is the client the request was made by.
	ClientID string `db:"client_id" golem:"type=varchar(2048)"`
	// RedirectURI is the address the response is sent to; it must be one of the client's registered URIs.
	RedirectURI string `db:"redirect_uri" golem:"type=varchar(2048)"`
	// State is the opaque value the client sent, echoed back unchanged.
	State string `db:"state" golem:"type=varchar(2048)"`
	// CodeChallenge is the PKCE challenge the exchange must prove it holds the verifier for.
	CodeChallenge string `db:"code_challenge" golem:"type=varchar(128)"`
	// Resource is the protected resource the tokens are for; it must equal the MCP endpoint.
	Resource string `db:"resource" golem:"type=varchar(2048)"`
	// Scope is the access the client asked for.
	Scope Scope `db:"scope"`
	// ExpiresAt is when the request or code stops being usable.
	ExpiresAt time.Time `db:"expires_at"`
	// UsedAt is when the code was exchanged; null until then, so a code works once.
	UsedAt golem.Null[time.Time] `db:"used_at"`
}

// GolemModel exposes no GraphQL operations for OAuthCode.
func (OAuthCode) GolemModel() golem.ModelSpec[OAuthCode] {
	return golem.DefineModel(
		golem.GraphQL[OAuthCode](golem.GraphQLOperations()),
	)
}

// DefinePolicy grants no access: OAuthCode rows are reached only through the server's own operations.
func (OAuthCode) DefinePolicy(*golem.Rules[OAuthCode], Actor) {}

// OAuthToken is one access or refresh token issued under an OAuthGrant. Only the hash of the token is stored. Refresh tokens rotate: using one marks it rotated and issues a new pair.
type OAuthToken struct {
	_ struct{} `golem:"model;id=nabu.OAuthToken;table=oauth_tokens"`
	_ struct{} `golem:"index=idx_oauth_tokens_grant(grant_id)"`

	// ID identifies the token; it is the CredentialID of a request authenticated with it.
	ID golem.UUID `db:"id" golem:"id=nabu.OAuthToken.ID;pk;default=uuid"`
	// GrantID is the OAuthGrant the token was issued under.
	GrantID golem.UUID `db:"grant_id"`
	// Kind is whether this is an access or a refresh token.
	Kind OAuthTokenKind `db:"kind"`
	// TokenHash is the hash of the token value, used to match a presented token.
	TokenHash string `db:"token_hash" golem:"unique;internal;type=varchar(64)"`
	// Resource is the protected resource the token is valid for.
	Resource string `db:"resource" golem:"type=varchar(2048)"`
	// Scope is the access the token carries; it never exceeds the grant's scope.
	Scope Scope `db:"scope" golem:"default=read"`
	// ExpiresAt is when the token stops being valid.
	ExpiresAt time.Time `db:"expires_at"`
	// RevokedAt is when the token was revoked; null while live.
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
	// RotatedAt is when a refresh token was exchanged for a new pair; a rotated token is no longer accepted.
	RotatedAt golem.Null[time.Time] `db:"rotated_at"`
}

// GolemModel exposes no GraphQL operations for OAuthToken.
func (OAuthToken) GolemModel() golem.ModelSpec[OAuthToken] {
	return golem.DefineModel(
		golem.GraphQL[OAuthToken](golem.GraphQLOperations()),
	)
}

// DefinePolicy grants no access: OAuthToken rows are reached only through the server's own operations.
func (OAuthToken) DefinePolicy(*golem.Rules[OAuthToken], Actor) {}
