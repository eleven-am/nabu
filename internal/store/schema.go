package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// Role is a user's authority in nabu.
type Role string

const (
	// RoleAdmin may manage invites and the shared bank, mail, logo and descriptor settings.
	RoleAdmin Role = "admin"
	// RoleMember is an ordinary user who sees only their own data.
	RoleMember Role = "member"
)

// GolemEnum declares the GraphQL values of Role.
func (Role) GolemEnum() golem.EnumSpec[Role] {
	return golem.DefineEnum(golem.EnumValue(RoleAdmin, golem.GraphQLValue("admin")), golem.EnumValue(RoleMember, golem.GraphQLValue("member")))
}

// Scope is how much a credential may do on its owner's behalf.
type Scope string

const (
	// ScopeRead permits reading only.
	ScopeRead Scope = "read"
	// ScopeReadWrite permits reading and every write operation.
	ScopeReadWrite Scope = "read_write"
)

// GolemEnum declares the GraphQL values of Scope.
func (Scope) GolemEnum() golem.EnumSpec[Scope] {
	return golem.DefineEnum(golem.EnumValue(ScopeRead, golem.GraphQLValue("read")), golem.EnumValue(ScopeReadWrite, golem.GraphQLValue("read_write")))
}

// CredentialKind is the way a Principal proved who it is. Each kind is re-checked against live data on every request by ResolveActor.
type CredentialKind string

const (
	// CredentialJWT is a session token issued at sign-in; it stays valid only while the user's CredentialVersion is unchanged.
	CredentialJWT CredentialKind = "jwt"
	// CredentialAPIKey is a user-created ApiKey; it stays valid until it expires or is revoked.
	CredentialAPIKey CredentialKind = "api_key"
	// CredentialOAuth is an OAuth access token granted to an MCP client; it stays valid while its grant and token are live.
	CredentialOAuth CredentialKind = "oauth"
	// CredentialInternal is the server acting for a user from a background job; it is built by InternalPrincipal and never presented by a client.
	CredentialInternal CredentialKind = "internal"
	// CredentialExternal is a request vouched for by the gateway in front of nabu through a signed assertion of an external identity.
	CredentialExternal CredentialKind = "external"
)

// Credential describes the credential that authenticated a request, beyond what Principal keeps: its kind and when it stops being valid, so the transport can renew or refuse it.
type Credential struct {
	// Kind is the CredentialKind that was presented.
	Kind CredentialKind
	// ExpiresAt is when the credential stops being valid.
	ExpiresAt time.Time
	// ExternalSignInAt is when the user signed in at the external provider; set only for session tokens that carry an external sign-in, and zero otherwise.
	ExternalSignInAt time.Time
}

// Principal is the caller identity the transport hands to the store: who is calling, with what scope, and which credential proved it. It is the P type parameter of System and Caller. A zero Principal is an unauthenticated caller.
//
// A Principal is a claim, not authority: ResolveActor turns it into an Actor only after re-checking the credential against current data.
type Principal struct {
	// UserID is the user the caller acts as.
	UserID golem.UUID
	// Scope is the access the credential grants.
	Scope Scope
	// Authenticated is false for an anonymous caller, who can read and write nothing.
	Authenticated bool
	// Credential is the kind of credential that authenticated the caller.
	Credential CredentialKind
	// CredentialID is the ID of the ApiKey or OAuthToken row behind the credential; zero for the other kinds.
	CredentialID golem.UUID
	// CredentialVersion is the user's credential version at the time the credential was issued.
	CredentialVersion int32

	// BrowserSession identifies a verified external browser session.
	BrowserSession bool

	mcpBearerDigest string
	scopeRole       Role
}

// InternalPrincipal returns the Principal a background job uses to act for a user with the given scope, bypassing the credential checks that apply to client credentials.
func InternalPrincipal(userID golem.UUID, scope Scope) Principal {
	return Principal{UserID: userID, Scope: scope, Authenticated: true, Credential: CredentialInternal}
}

// Actor is the verified caller that every model policy is evaluated against. ResolveActor derives it from a rechecked credential.
type Actor struct {
	// UserID is the user the caller acts as; policies compare it with each row's owner.
	UserID golem.UUID
	// Role is the effective role for this credential.
	Role Role
	// Scope is the access the credential grants.
	Scope Scope
	// Authenticated is false for an anonymous caller; every policy grants such a caller nothing.
	Authenticated bool
	// Credential is the kind of credential that authenticated the caller.
	Credential CredentialKind

	roleFromScopes bool
}

// writable reports whether the actor may change data: it must be authenticated and hold a read-write scope.
func writable(actor Actor) bool {
	return actor.Authenticated && actor.Scope == ScopeReadWrite
}

// ResolveActor turns a Principal into an Actor. An unauthenticated Principal yields
// the zero Actor. Otherwise the user must exist and the credential must still be
// valid and belong to that user. An invalid credential wraps ErrCredentialRejected.
// The effective role comes from verified scope admission or the current user row.
func ResolveActor(ctx context.Context, system System[Principal], principal Principal) (Actor, error) {
	if !principal.Authenticated {
		return Actor{}, nil
	}
	role, err := recheckCredential(ctx, system, principal)
	if err != nil {
		return Actor{}, err
	}
	roleFromScopes := principal.scopeRole != ""
	if roleFromScopes {
		role = principal.scopeRole
	}
	return Actor{
		UserID: principal.UserID, Scope: principal.Scope, Authenticated: true, Credential: principal.Credential,
		Role: role, roleFromScopes: roleFromScopes,
	}, nil
}

// DefineSchema registers every nabu model, the Actor type and the SQLite provider with the golem schema named "nabu". Adding a model to the store means adding it here.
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
	golem.Model[LedgerRevision](schema)
	golem.Model[MCPApproval](schema)
	golem.Model[MCPBankRequest](schema)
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
