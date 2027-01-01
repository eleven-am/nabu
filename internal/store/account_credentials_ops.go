package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
)

// inviteReturned selects the invite fields returned to clients, never the code hash.
func inviteReturned() golem.Projection[Invite] {
	return Invites.Select(Invites.ID, Invites.Email, Invites.ExpiresAt, Invites.UsedBy, Invites.UsedAt, Invites.RevokedAt, Invites.CreatedAt)
}

// apiKeyReturned selects the API key fields returned to clients, never the key hash.
func apiKeyReturned() golem.Projection[ApiKey] {
	return ApiKeys.Select(ApiKeys.ID, ApiKeys.Name, ApiKeys.Scope, ApiKeys.Prefix, ApiKeys.ExpiresAt, ApiKeys.RevokedAt, ApiKeys.CreatedAt)
}

// CreateInvite creates a single-use invite addressed to an email and returns the code
// once, with the invite row. Only an administrator on a read-write browser session
// may call it, and only while sign-in is built in. The lifetime defaults to 7 days
// (maximum 30). Inside one transaction it checks the per-admin open-invite limit,
// stores the hashed code, and, when mail settings exist, seals the code and enqueues
// the invite email; Emailed reports whether it did. It refuses an invalid email or
// lifetime and the open-invite limit.
func CreateInvite(ctx context.Context, caller *Caller[Principal], args CreateInviteArgs) (CreatedInvite, error) {
	if err := requireBrowserSession(ctx, "createInvite"); err != nil {
		return CreatedInvite{}, err
	}
	deps, err := installedForBuiltinAuth("createInvite")
	if err != nil {
		return CreatedInvite{}, err
	}
	expiresAt, err := inviteLifetime.expiry(args.ExpiresInDays, deps.Now())
	if err != nil {
		return CreatedInvite{}, err
	}
	email, err := NormalizeEmail(args.Email)
	if err != nil {
		return CreatedInvite{}, refuseInvalidEmail("createInvite", err)
	}
	var invite golem.Row[Invite]
	var code credential.InviteCode
	var emailed bool
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		var generated error
		if code, generated = deps.InviteCodes(InviteHashKey(deps)); generated != nil {
			return generated
		}
		if limited := requireInviteSlot(ctx, tx, golem.ActorFrom[Actor](ctx).UserID, deps.Now()); limited != nil {
			return limited
		}
		var created error
		invite, created = tx.Invites.Create(ctx, Invites.Create(
			Invites.CreatedBy.Create(golem.ActorFrom[Actor](ctx).UserID),
			Invites.CodeHash.Create(code.Hash),
			Invites.Email.Create(email),
			Invites.ExpiresAt.Create(expiresAt),
		), inviteReturned())
		if created != nil {
			return created
		}
		emailed, created = enqueueInviteEmail(ctx, tx, deps, invite, code.Raw)
		return created
	}, golem.RetryConflicts(inviteCodeRetries))
	if err != nil {
		return CreatedInvite{}, err
	}
	return CreatedInvite{Code: code.Raw, Invite: invite, Emailed: emailed}, nil
}

// RevokeInvite revokes an invite of the caller by id and returns it. It needs a
// read-write credential. Revoking an already revoked invite returns it unchanged; a
// used invite is refused with INVITE_USED. Only administrators may revoke, and only
// their own invites; for anyone else the invite is not found.
func RevokeInvite(ctx context.Context, caller *Caller[Principal], args RevokeInviteArgs) (golem.Row[Invite], error) {
	if err := requireWritable(ctx, "revokeInvite"); err != nil {
		return golem.Row[Invite]{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.Row[Invite]{}, err
	}
	var revoked golem.Row[Invite]
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		invite, err := tx.Invites.FindUnique(ctx, Invites.ByID.Value(args.ID), Invites.Select(Invites.UsedAt, Invites.RevokedAt))
		if err != nil {
			return err
		}
		if golem.Value(invite, Invites.UsedAt).IsPresent() {
			return refuseRevokeUsedInvite(nil)
		}
		if golem.Value(invite, Invites.RevokedAt).IsPresent() {
			revoked, err = tx.Invites.FindUnique(ctx, Invites.ByID.Value(args.ID), inviteReturned())
			return err
		}
		revoked, err = tx.Invites.Update(ctx, Invites.ByID.Value(args.ID), Invites.Update(Invites.RevokedAt.Set(deps.Now())), inviteReturned())
		return err
	}, golem.RetryConflicts(identityConflictRetries))
	return revoked, err
}

// CreateApiKey creates an API key for the caller and returns the raw key once, with
// the stored row. It needs a read-write browser session and built-in sign-in. The
// scope defaults to read and the lifetime to 90 days (maximum 365). Only the key's
// hash and prefix are stored. It refuses an invalid lifetime.
func CreateApiKey(ctx context.Context, caller *Caller[Principal], args CreateApiKeyArgs) (CreatedApiKey, error) {
	if err := requireBrowserSession(ctx, "createApiKey"); err != nil {
		return CreatedApiKey{}, err
	}
	deps, err := installedForBuiltinAuth("createApiKey")
	if err != nil {
		return CreatedApiKey{}, err
	}
	expiresAt, err := apiKeyLifetime.expiry(args.ExpiresInDays, deps.Now())
	if err != nil {
		return CreatedApiKey{}, err
	}
	scope := ScopeRead
	if requested, ok := args.Scope.Get(); ok {
		scope = requested
	}
	key, err := credential.NewAPIKey()
	if err != nil {
		return CreatedApiKey{}, err
	}
	row, err := caller.ApiKeys.Create(ctx, ApiKeys.Create(
		ApiKeys.UserID.Create(golem.ActorFrom[Actor](ctx).UserID),
		ApiKeys.Name.Create(args.Name),
		ApiKeys.Scope.Create(scope),
		ApiKeys.KeyHash.Create(key.Hash),
		ApiKeys.Prefix.Create(key.Prefix),
		ApiKeys.ExpiresAt.Create(expiresAt),
	), apiKeyReturned())
	if err != nil {
		return CreatedApiKey{}, err
	}
	return CreatedApiKey{Key: key.Raw, ApiKey: row}, nil
}

// RevokeApiKey revokes an API key of the caller by id and returns it. It needs a
// read-write credential; revoking an already revoked key returns it unchanged.
func RevokeApiKey(ctx context.Context, caller *Caller[Principal], args RevokeApiKeyArgs) (golem.Row[ApiKey], error) {
	if err := requireWritable(ctx, "revokeApiKey"); err != nil {
		return golem.Row[ApiKey]{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.Row[ApiKey]{}, err
	}
	var revoked golem.Row[ApiKey]
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		key, err := tx.ApiKeys.FindUnique(ctx, ApiKeys.ByID.Value(args.ID), ApiKeys.Select(ApiKeys.RevokedAt))
		if err != nil {
			return err
		}
		if golem.Value(key, ApiKeys.RevokedAt).IsPresent() {
			revoked, err = tx.ApiKeys.FindUnique(ctx, ApiKeys.ByID.Value(args.ID), apiKeyReturned())
			return err
		}
		revoked, err = tx.ApiKeys.Update(ctx, ApiKeys.ByID.Value(args.ID), ApiKeys.Update(ApiKeys.RevokedAt.Set(deps.Now())), apiKeyReturned())
		return err
	}, golem.RetryConflicts(identityConflictRetries))
	return revoked, err
}

// AuthenticateBearer resolves a presented bearer string to a Principal and the
// credential's kind and expiry. The string is routed by its shape to API key, OAuth
// token or session JWT checks. A JWT is verified and then rechecked against the user
// row (it must exist and carry the current credential version). An API key is only
// checked to exist, be unrevoked and unexpired, and an OAuth access token only to be
// live, for the MCP resource and with an unrevoked grant; neither reads the user row
// here. ResolveActor still rechecks the user row for every credential on each request.
// Every rejection wraps ErrCredentialRejected.
func AuthenticateBearer(ctx context.Context, system System[Principal], deps Dependencies, raw string) (Principal, Credential, error) {
	switch {
	case credential.IsAPIKey(raw):
		return authenticateAPIKey(ctx, system, deps.Now(), raw)
	case credential.IsOAuthSecret(raw):
		return authenticateOAuthToken(ctx, system, deps, raw)
	default:
		return authenticateJWT(ctx, system, deps, raw)
	}
}

// authenticateJWT verifies a session token's signature, expiry and credential version
// against the user and, under single sign-on, against the configured issuer.
func authenticateJWT(ctx context.Context, system System[Principal], deps Dependencies, raw string) (Principal, Credential, error) {
	claims, err := deps.Tokens.Parse(raw)
	if err != nil {
		return Principal{}, Credential{}, fmt.Errorf("%w: %w", ErrCredentialRejected, err)
	}
	userID, err := golem.ParseUUID(claims.UserID)
	if err != nil {
		return Principal{}, Credential{}, fmt.Errorf("%w: subject is not a user id", ErrCredentialRejected)
	}
	principal := Principal{UserID: userID, Scope: ScopeReadWrite, Authenticated: true, Credential: CredentialJWT, CredentialVersion: claims.Version}
	if _, err := recheckCredential(ctx, system, principal); err != nil {
		return Principal{}, Credential{}, err
	}
	if err = requireIssuerSession(ctx, system, deps, principal.UserID, claims); err != nil {
		return Principal{}, Credential{}, err
	}
	return principal, Credential{Kind: CredentialJWT, ExpiresAt: claims.ExpiresAt, ExternalSignInAt: claims.ExternalSignInAt}, nil
}

// requireIssuerSession, in single sign-on mode only, rejects sessions not issued by
// single sign-on and users not linked to the configured issuer.
func requireIssuerSession(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID, claims credential.Claims) error {
	if deps.Auth.Mode != config.AuthOIDC {
		return nil
	}
	if claims.ExternalSignInAt.IsZero() {
		return fmt.Errorf("%w: the session was not issued by single sign-on", ErrCredentialRejected)
	}
	user, found, err := system.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(userID)), Users.Select(Users.ExternalIssuer))
	if err != nil {
		return err
	}
	if issuer, _ := golem.Value(user, Users.ExternalIssuer).Get(); !found || issuer != deps.Auth.ExternalIssuer {
		return fmt.Errorf("%w: the user is not linked to the configured issuer", ErrCredentialRejected)
	}
	return nil
}

// authenticateAPIKey resolves a raw API key to its owner's Principal, scope and expiry.
func authenticateAPIKey(ctx context.Context, system System[Principal], now time.Time, raw string) (Principal, Credential, error) {
	key, err := liveAPIKey(ctx, system, now, ApiKeys.KeyHash.Eq(credential.HashAPIKey(raw)))
	if err != nil {
		return Principal{}, Credential{}, err
	}
	principal := Principal{UserID: key.userID, Scope: key.scope, Authenticated: true, Credential: CredentialAPIKey, CredentialID: key.id}
	return principal, Credential{Kind: CredentialAPIKey, ExpiresAt: key.expiresAt}, nil
}

// apiKeyRecord is the part of an API key row needed to authenticate it.
type apiKeyRecord struct {
	id        golem.UUID
	userID    golem.UUID
	scope     Scope
	expiresAt time.Time
}

// liveAPIKey finds the API key matching the predicate and rejects it when unknown,
// revoked or expired.
func liveAPIKey(ctx context.Context, system System[Principal], now time.Time, identifies golem.Predicate[ApiKey]) (apiKeyRecord, error) {
	key, found, err := system.ApiKeys.FindFirst(ctx,
		ApiKeys.Where(identifies),
		ApiKeys.Select(ApiKeys.ID, ApiKeys.UserID, ApiKeys.Scope, ApiKeys.ExpiresAt, ApiKeys.RevokedAt),
	)
	if err != nil {
		return apiKeyRecord{}, err
	}
	if !found {
		return apiKeyRecord{}, fmt.Errorf("%w: unknown api key", ErrCredentialRejected)
	}
	if golem.Value(key, ApiKeys.RevokedAt).IsPresent() {
		return apiKeyRecord{}, fmt.Errorf("%w: api key revoked", ErrCredentialRejected)
	}
	record := apiKeyRecord{}
	record.id, _ = golem.Value(key, ApiKeys.ID).Get()
	record.userID, _ = golem.Value(key, ApiKeys.UserID).Get()
	record.scope, _ = golem.Value(key, ApiKeys.Scope).Get()
	record.expiresAt, _ = golem.Value(key, ApiKeys.ExpiresAt).Get()
	if !record.expiresAt.After(now) {
		return apiKeyRecord{}, fmt.Errorf("%w: api key expired", ErrCredentialRejected)
	}
	return record, nil
}

// recheckCredential confirms against the store that the principal's user exists and
// that its credential is still valid: a JWT must carry the current credential
// version, API keys and OAuth tokens must be live and owned by the user. It returns
// the user's current role.
func recheckCredential(ctx context.Context, system System[Principal], principal Principal) (Role, error) {
	deps, err := installed()
	if err != nil {
		return "", err
	}
	user, found, err := system.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(principal.UserID)), Users.Select(Users.Role, Users.CredentialVersion))
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("%w: unknown user", ErrCredentialRejected)
	}
	role, _ := golem.Value(user, Users.Role).Get()
	switch principal.Credential {
	case CredentialInternal, CredentialExternal:
		return role, nil
	case CredentialJWT:
		if version, _ := golem.Value(user, Users.CredentialVersion).Get(); version != principal.CredentialVersion {
			return "", fmt.Errorf("%w: credentials were replaced", ErrCredentialRejected)
		}
		return role, nil
	case CredentialAPIKey:
		key, err := liveAPIKey(ctx, system, deps.Now(), ApiKeys.ID.Eq(principal.CredentialID))
		if err != nil {
			return "", err
		}
		return role, requireOwnedBy(key.userID, principal)
	case CredentialOAuth:
		grant, err := liveOAuthGrant(ctx, system, deps, OAuthTokens.ID.Eq(principal.CredentialID))
		if err != nil {
			return "", err
		}
		return role, requireOwnedBy(grant.userID, principal)
	default:
		return "", fmt.Errorf("%w: unknown credential kind", ErrCredentialRejected)
	}
}

// requireOwnedBy rejects a credential that belongs to a different user.
func requireOwnedBy(owner golem.UUID, principal Principal) error {
	if owner != principal.UserID {
		return fmt.Errorf("%w: credential belongs to another user", ErrCredentialRejected)
	}
	return nil
}

// ChangePassword replaces the caller's password and returns true. It needs a
// read-write credential and built-in sign-in. In one transaction it verifies the
// current password, requires the new one to be valid and different, stores the new
// hash, ends all browser sessions and revokes the user's API keys and OAuth grants.
// It refuses WRONG_PASSWORD, WEAK_PASSWORD and PASSWORD_UNCHANGED.
func ChangePassword(ctx context.Context, caller *Caller[Principal], args ChangePasswordArgs) (bool, error) {
	if err := requireWritable(ctx, "changePassword"); err != nil {
		return false, err
	}
	deps, err := installedForBuiltinAuth("changePassword")
	if err != nil {
		return false, err
	}
	if err = credential.ValidateNewPassword(args.NewPassword); err != nil {
		return false, refuseWeakNewPassword(err)
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		return replacePassword(ctx, SystemEscape(tx), deps, userID, args)
	}, golem.RetryConflicts(identityConflictRetries))
	return err == nil, err
}

// replacePassword performs the verified password swap and the session and credential
// revocation for ChangePassword.
func replacePassword(ctx context.Context, system *SystemTx[Principal], deps Dependencies, userID golem.UUID, args ChangePasswordArgs) error {
	user, found, err := system.Users.FindFirst(ctx,
		Users.Where(Users.ID.Eq(userID)),
		Users.Select(Users.PasswordHash),
	)
	if err != nil {
		return err
	}
	currentHash, _ := golem.Value(user, Users.PasswordHash).Get()
	if !deps.Passwords.Verify(currentHash, found, args.CurrentPassword) {
		return refuseWrongPassword(nil)
	}
	if args.NewPassword == args.CurrentPassword {
		return refusePasswordUnchanged(nil)
	}
	hash, err := deps.Passwords.Hash(args.NewPassword)
	if err != nil {
		return err
	}
	replaced, err := system.Users.UpdateMany(ctx, Users.ID.Eq(userID), Users.UpdateMany(Users.System().PasswordHash.Set(hash)))
	if err != nil {
		return err
	}
	if replaced != 1 {
		return errors.New("password update did not reach exactly one user")
	}
	if err = endBrowserSessions(ctx, system, userID); err != nil {
		return err
	}
	return revokeMachineCredentials(ctx, system, userID, deps.Now())
}

// revokeMachineCredentials revokes the user's unrevoked API keys and OAuth grants.
func revokeMachineCredentials(ctx context.Context, system *SystemTx[Principal], userID golem.UUID, now time.Time) error {
	if _, err := system.ApiKeys.UpdateMany(ctx,
		golem.And(ApiKeys.UserID.Eq(userID), ApiKeys.RevokedAt.IsNull()),
		ApiKeys.UpdateMany(ApiKeys.RevokedAt.Set(now)),
	); err != nil {
		return err
	}
	return revokeGrantsOf(ctx, system, userID, now)
}

// SignOutEverywhere ends every browser session of the user who owns the given session
// token by incrementing the credential version. It fails with ErrCredentialRejected
// when the token is not valid.
func SignOutEverywhere(ctx context.Context, system System[Principal], deps Dependencies, sessionToken string) error {
	principal, _, err := authenticateJWT(ctx, system, deps, sessionToken)
	if err != nil {
		return err
	}
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		return endBrowserSessions(ctx, tx, principal.UserID)
	}, golem.RetryConflicts(identityConflictRetries))
}

// endBrowserSessions increments the user's credential version, invalidating every
// issued session token.
func endBrowserSessions(ctx context.Context, system *SystemTx[Principal], userID golem.UUID) error {
	ended, err := system.Users.UpdateMany(ctx, Users.ID.Eq(userID), Users.UpdateMany(Users.System().CredentialVersion.Increment(1)))
	if err != nil {
		return err
	}
	if ended != 1 {
		return errors.New("credential version update did not reach exactly one user")
	}
	return nil
}
