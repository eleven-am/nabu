package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type OAuthClientKind string

const (
	OAuthClientDCR  OAuthClientKind = "dcr"
	OAuthClientCIMD OAuthClientKind = "cimd"
)

func (OAuthClientKind) GolemEnum() golem.EnumSpec[OAuthClientKind] {
	return golem.DefineEnum(golem.EnumValue(OAuthClientDCR, golem.GraphQLValue("dcr")), golem.EnumValue(OAuthClientCIMD, golem.GraphQLValue("cimd")))
}

type OAuthCodeStatus string

const (
	OAuthCodePending OAuthCodeStatus = "pending"
	OAuthCodeIssued  OAuthCodeStatus = "issued"
)

func (OAuthCodeStatus) GolemEnum() golem.EnumSpec[OAuthCodeStatus] {
	return golem.DefineEnum(golem.EnumValue(OAuthCodePending, golem.GraphQLValue("pending")), golem.EnumValue(OAuthCodeIssued, golem.GraphQLValue("issued")))
}

type OAuthTokenKind string

const (
	OAuthTokenAccess  OAuthTokenKind = "access"
	OAuthTokenRefresh OAuthTokenKind = "refresh"
)

func (OAuthTokenKind) GolemEnum() golem.EnumSpec[OAuthTokenKind] {
	return golem.DefineEnum(golem.EnumValue(OAuthTokenAccess, golem.GraphQLValue("access")), golem.EnumValue(OAuthTokenRefresh, golem.GraphQLValue("refresh")))
}

type OAuthClient struct {
	_ struct{} `golem:"model;id=nabu.OAuthClient;table=oauth_clients"`

	ID                golem.UUID            `db:"id" golem:"id=nabu.OAuthClient.ID;pk;default=uuid"`
	ClientID          string                `db:"client_id" golem:"unique;type=varchar(2048)"`
	Kind              OAuthClientKind       `db:"kind"`
	ClientName        string                `db:"client_name" golem:"type=varchar(100)"`
	RedirectURIs      golem.List[string]    `db:"redirect_uris"`
	MetadataExpiresAt golem.Null[time.Time] `db:"metadata_expires_at"`
	CreatedAt         time.Time             `db:"created_at" golem:"default=now;immutable"`
}

func (OAuthClient) GolemModel() golem.ModelSpec[OAuthClient] {
	return golem.DefineModel(
		golem.GraphQL[OAuthClient](golem.GraphQLOperations()),
	)
}

func (OAuthClient) DefinePolicy(*golem.Rules[OAuthClient], Actor) {}

type OAuthGrant struct {
	_ struct{} `golem:"model;id=nabu.OAuthGrant;table=oauth_grants;graphql=OauthGrant"`
	_ struct{} `golem:"unique=uq_oauth_grants_user_client(user_id,client_id)"`

	ID         golem.UUID            `db:"id" golem:"id=nabu.OAuthGrant.ID;pk;default=uuid"`
	UserID     golem.UUID            `db:"user_id" golem:"internal;immutable"`
	ClientID   string                `db:"client_id" golem:"internal;immutable;type=varchar(2048)"`
	ClientName string                `db:"client_name" golem:"immutable;type=varchar(100)"`
	Scope      Scope                 `db:"scope"`
	CreatedAt  time.Time             `db:"created_at" golem:"default=now;readonly"`
	LastUsedAt golem.Null[time.Time] `db:"last_used_at"`
	RevokedAt  golem.Null[time.Time] `db:"revoked_at"`
}

func (OAuthGrant) GolemModel() golem.ModelSpec[OAuthGrant] {
	return golem.DefineModel(
		golem.Subscriptions[OAuthGrant](),
		golem.GraphQL[OAuthGrant](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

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

type OAuthCode struct {
	_ struct{} `golem:"model;id=nabu.OAuthCode;table=oauth_codes"`

	ID            golem.UUID             `db:"id" golem:"id=nabu.OAuthCode.ID;pk;default=uuid"`
	Status        OAuthCodeStatus        `db:"status"`
	SecretHash    string                 `db:"secret_hash" golem:"unique;internal;type=varchar(64)"`
	UserID        golem.Null[golem.UUID] `db:"user_id"`
	ClientID      string                 `db:"client_id" golem:"type=varchar(2048)"`
	RedirectURI   string                 `db:"redirect_uri" golem:"type=varchar(2048)"`
	State         string                 `db:"state" golem:"type=varchar(2048)"`
	CodeChallenge string                 `db:"code_challenge" golem:"type=varchar(128)"`
	Resource      string                 `db:"resource" golem:"type=varchar(2048)"`
	Scope         Scope                  `db:"scope"`
	ExpiresAt     time.Time              `db:"expires_at"`
	UsedAt        golem.Null[time.Time]  `db:"used_at"`
}

func (OAuthCode) GolemModel() golem.ModelSpec[OAuthCode] {
	return golem.DefineModel(
		golem.GraphQL[OAuthCode](golem.GraphQLOperations()),
	)
}

func (OAuthCode) DefinePolicy(*golem.Rules[OAuthCode], Actor) {}

type OAuthToken struct {
	_ struct{} `golem:"model;id=nabu.OAuthToken;table=oauth_tokens"`
	_ struct{} `golem:"index=idx_oauth_tokens_grant(grant_id)"`

	ID        golem.UUID            `db:"id" golem:"id=nabu.OAuthToken.ID;pk;default=uuid"`
	GrantID   golem.UUID            `db:"grant_id"`
	Kind      OAuthTokenKind        `db:"kind"`
	TokenHash string                `db:"token_hash" golem:"unique;internal;type=varchar(64)"`
	Resource  string                `db:"resource" golem:"type=varchar(2048)"`
	Scope     Scope                 `db:"scope" golem:"default=read"`
	ExpiresAt time.Time             `db:"expires_at"`
	RevokedAt golem.Null[time.Time] `db:"revoked_at"`
	RotatedAt golem.Null[time.Time] `db:"rotated_at"`
}

func (OAuthToken) GolemModel() golem.ModelSpec[OAuthToken] {
	return golem.DefineModel(
		golem.GraphQL[OAuthToken](golem.GraphQLOperations()),
	)
}

func (OAuthToken) DefinePolicy(*golem.Rules[OAuthToken], Actor) {}
