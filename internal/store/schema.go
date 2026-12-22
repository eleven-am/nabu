package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

func (Role) GolemEnum() golem.EnumSpec[Role] {
	return golem.DefineEnum(golem.EnumValue(RoleAdmin, golem.GraphQLValue("admin")), golem.EnumValue(RoleMember, golem.GraphQLValue("member")))
}

type Scope string

const (
	ScopeRead      Scope = "read"
	ScopeReadWrite Scope = "read_write"
)

func (Scope) GolemEnum() golem.EnumSpec[Scope] {
	return golem.DefineEnum(golem.EnumValue(ScopeRead, golem.GraphQLValue("read")), golem.EnumValue(ScopeReadWrite, golem.GraphQLValue("read_write")))
}

type CredentialKind string

const (
	CredentialJWT      CredentialKind = "jwt"
	CredentialAPIKey   CredentialKind = "api_key"
	CredentialOAuth    CredentialKind = "oauth"
	CredentialInternal CredentialKind = "internal"
	CredentialExternal CredentialKind = "external"
)

type Credential struct {
	Kind             CredentialKind
	ExpiresAt        time.Time
	ExternalSignInAt time.Time
}

type Principal struct {
	UserID            golem.UUID
	Scope             Scope
	Authenticated     bool
	Credential        CredentialKind
	CredentialID      golem.UUID
	CredentialVersion int32
}

func InternalPrincipal(userID golem.UUID, scope Scope) Principal {
	return Principal{UserID: userID, Scope: scope, Authenticated: true, Credential: CredentialInternal}
}

type Actor struct {
	UserID        golem.UUID
	Role          Role
	Scope         Scope
	Authenticated bool
	Credential    CredentialKind
}

func writable(actor Actor) bool {
	return actor.Authenticated && actor.Scope == ScopeReadWrite
}

func ResolveActor(ctx context.Context, system System[Principal], principal Principal) (Actor, error) {
	if !principal.Authenticated {
		return Actor{}, nil
	}
	role, err := recheckCredential(ctx, system, principal)
	if err != nil {
		return Actor{}, err
	}
	return Actor{UserID: principal.UserID, Role: role, Scope: principal.Scope, Authenticated: true, Credential: principal.Credential}, nil
}

func DefineSchema(schema *golem.Schema) {
	golem.SchemaName(schema, "nabu")
	golem.Actor[Actor](schema)
	golem.Model[User](schema)
	golem.Model[ApiKey](schema)
	golem.Model[Invite](schema)
	golem.Model[OAuthClient](schema)
	golem.Model[OAuthGrant](schema)
	golem.Model[OAuthCode](schema)
	golem.Model[OAuthToken](schema)
	golem.Model[BankingCredential](schema)
	golem.Model[PendingConnection](schema)
	golem.Model[BankSession](schema)
	golem.Model[Account](schema)
	golem.Model[Record](schema)
	golem.Model[Event](schema)
	golem.Model[Correction](schema)
	golem.Model[PayeeRule](schema)
	golem.Model[Category](schema)
	golem.Model[DeletedBuiltinCategory](schema)
	golem.Model[RecurringSeries](schema)
	golem.Model[PayeeIdentity](schema)
	golem.Model[LogoImage](schema)
	golem.Model[LogoSettings](schema)
	golem.Model[DescriptorSettings](schema)
	golem.Model[MailSettings](schema)
	golem.Model[ReminderLog](schema)
	golem.Model[Alert](schema)
	golem.Model[NotificationPreference](schema)
	golem.Model[Balance](schema)
	golem.Model[SyncRun](schema)
	golem.Model[Tab](schema)
	golem.Model[TabMember](schema)
	golem.WithDataIncarnation(schema)
	golem.Providers(schema, golem.SQLite)
}
