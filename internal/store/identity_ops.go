package store

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
)

const (
	identityConflictRetries  = 3
	inviteCodeRetries        = 8
	maxEmailLength           = 254
	initialCredentialVersion = 0
)

// ErrCredentialRejected wraps every refusal of a presented credential: a malformed,
// unknown, revoked, expired or replaced token, key or grant, or a credential of
// another user.
var ErrCredentialRejected = errors.New("invalid bearer credential")

// refusal describes one user-facing input error: its reason code, the operation and
// field it belongs to, and the message shown.
type refusal struct {
	reason    golem.Reason
	operation string
	field     string
	message   string
}

// err builds the golem input error for the refusal around an optional cause.
func (r refusal) err(cause error) error {
	return golem.InputError(r.reason, r.operation, r.field, r.message, cause)
}

var (
	refuseInvalidUsername    = refusal{"INVALID_USERNAME", "signUp", "username", "username must be 3-64 characters: letters, digits, '.', '_' or '-'"}.err
	refuseWeakPassword       = refusal{"WEAK_PASSWORD", "signUp", "password", "password must be 12-72 bytes"}.err
	refuseInviteRequired     = refusal{"INVITE_REQUIRED", "signUp", "inviteCode", "an invite code is required"}.err
	refuseInviteInvalid      = refusal{"INVITE_INVALID", "signUp", "inviteCode", "the invite code is not valid"}.err
	refuseInviteUsed         = refusal{"INVITE_USED", "signUp", "inviteCode", "the invite code has already been used"}.err
	refuseInviteExpired      = refusal{"INVITE_EXPIRED", "signUp", "inviteCode", "the invite code has expired"}.err
	refuseUsernameTaken      = refusal{"USERNAME_TAKEN", "signUp", "username", "the username is already taken"}.err
	refuseInvalidCredentials = refusal{"INVALID_CREDENTIALS", "login", "", "invalid username or password"}.err
	refuseRevokeUsedInvite   = refusal{"INVITE_USED", "revokeInvite", "id", "a used invite cannot be revoked"}.err
	refuseWrongPassword      = refusal{"WRONG_PASSWORD", "changePassword", "currentPassword", "the current password is incorrect"}.err
	refuseWeakNewPassword    = refusal{"WEAK_PASSWORD", "changePassword", "newPassword", "password must be 12-72 bytes"}.err
	refusePasswordUnchanged  = refusal{"PASSWORD_UNCHANGED", "changePassword", "newPassword", "the new password must differ from the current one"}.err
)

// refuseInvalidEmail refuses an email that does not parse as a bare address.
func refuseInvalidEmail(operation string, cause error) error {
	return refusal{"INVALID_EMAIL", operation, "email", "email must be a valid address"}.err(cause)
}

// refuseEmailTaken refuses an email already held by another account.
func refuseEmailTaken(operation string) error {
	return refusal{"EMAIL_TAKEN", operation, "email", "the email is already in use"}.err(nil)
}

// NormalizeEmail trims and lowercases an email and returns it when it is a bare address
// of at most 254 bytes (no display name or comment); otherwise it returns an error
// saying why. It performs no I/O.
func NormalizeEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || len(trimmed) > maxEmailLength {
		return "", errors.New("email length is out of range")
	}
	parsed, err := mail.ParseAddress(trimmed)
	if err != nil {
		return "", err
	}
	if parsed.Address != trimmed {
		return "", errors.New("email must be a bare address")
	}
	return trimmed, nil
}

// requireWritable fails with a not-granted error unless the calling actor is
// authenticated with a read-write credential.
func requireWritable(ctx context.Context, operation string) error {
	if writable(golem.ActorFrom[Actor](ctx)) {
		return nil
	}
	return notGranted(operation, operation+" needs a read_write credential")
}

// requireBrowserSession requires a writable actor whose credential is a browser
// session (JWT, external or internal); API keys and OAuth tokens are refused.
func requireBrowserSession(ctx context.Context, operation string) error {
	if err := requireWritable(ctx, operation); err != nil {
		return err
	}
	switch golem.ActorFrom[Actor](ctx).Credential {
	case CredentialJWT, CredentialExternal, CredentialInternal:
		return nil
	}
	return notGranted(operation, operation+" needs a browser session, not an API key or OAuth token")
}

// requireAdmin fails with a not-granted error unless the calling actor is an
// authenticated administrator.
func requireAdmin(ctx context.Context, operation string) error {
	actor := golem.ActorFrom[Actor](ctx)
	if actor.Authenticated && actor.Role == RoleAdmin {
		return nil
	}
	return notGranted(operation, operation+" is for administrators")
}

// installedForBuiltinAuth returns the installed dependencies for an operation that only
// exists when nabu manages sign-in itself; with an external identity provider it
// fails with a not-granted error.
func installedForBuiltinAuth(operation string) (Dependencies, error) {
	deps, err := installed()
	if err != nil {
		return Dependencies{}, err
	}
	if !deps.Auth.Builtin() {
		return Dependencies{}, notGranted(operation, operation+" is unavailable: nabu's sign-in is managed by an external identity provider")
	}
	return deps, nil
}

// notGranted builds a forbidden error with the not-granted reason.
func notGranted(operation, message string) error {
	return golem.RuntimeOperationErrorWithReason(golem.CodeForbidden, golem.ReasonNotGranted, operation, golem.ModelID{}, golem.FieldID{}, message, nil)
}

// lifetimeLimit is the default and maximum lifetime, in days, that a credential
// operation grants.
type lifetimeLimit struct {
	operation   string
	defaultDays int32
	maxDays     int32
}

var (
	inviteLifetime = lifetimeLimit{operation: "createInvite", defaultDays: 7, maxDays: 30}
	apiKeyLifetime = lifetimeLimit{operation: "createApiKey", defaultDays: 90, maxDays: 365}
)

// expiry returns now plus the requested days, or the default when none was given. A
// null or out-of-range request is refused with INVALID_EXPIRY.
func (l lifetimeLimit) expiry(requested golem.InputValue[int32], now time.Time) (time.Time, error) {
	days := l.defaultDays
	if requested.IsNull() {
		return time.Time{}, l.refuse()
	}
	if value, ok := requested.Get(); ok {
		days = value
	}
	if days < 1 || days > l.maxDays {
		return time.Time{}, l.refuse()
	}
	return now.Add(time.Duration(days) * 24 * time.Hour), nil
}

// refuse builds the INVALID_EXPIRY refusal naming the maximum.
func (l lifetimeLimit) refuse() error {
	message := fmt.Sprintf("expiresInDays must be between 1 and %d", l.maxDays)
	return refusal{"INVALID_EXPIRY", l.operation, "expiresInDays", message}.err(nil)
}

// AccessToken is a freshly signed browser session token and when it expires.
type AccessToken struct {
	Token     string
	ExpiresAt time.Time
}

// SignUpArgs are the inputs of SignUp: the new account's email, username and password,
// and the invite code, which is required for every account after the first.
type SignUpArgs struct {
	Email      string
	Username   string
	Password   string
	InviteCode golem.InputValue[string]
}

// LoginArgs are the username and password presented to Login.
type LoginArgs struct {
	Username string
	Password string
}

// registration is a validated sign-up: normalised username and email, the password
// hash and the trimmed invite code.
type registration struct {
	username     string
	email        string
	passwordHash string
	inviteCode   string
}

// newRegistration validates and normalises the sign-up inputs and hashes the password.
// It refuses an invalid username or email and a weak password.
func newRegistration(deps Dependencies, args SignUpArgs) (registration, error) {
	username, err := credential.NormalizeUsername(args.Username)
	if err != nil {
		return registration{}, refuseInvalidUsername(err)
	}
	email, err := NormalizeEmail(args.Email)
	if err != nil {
		return registration{}, refuseInvalidEmail("signUp", err)
	}
	if err = credential.ValidateNewPassword(args.Password); err != nil {
		return registration{}, refuseWeakPassword(err)
	}
	hash, err := deps.Passwords.Hash(args.Password)
	if err != nil {
		return registration{}, err
	}
	code, _ := args.InviteCode.Get()
	return registration{username: username, email: email, passwordHash: hash, inviteCode: strings.TrimSpace(code)}, nil
}

// SignUp creates an account and returns its first session token. Anyone may call it
// while nabu manages sign-in itself. The first account ever created needs no invite
// and becomes admin; every later one needs a valid invite code addressed to its
// email, which is claimed in the same transaction, and becomes a member. A new user
// also gets the built-in categories.
//
// It refuses an invalid username, email or password, a missing, invalid, used or
// expired invite, and a taken username or email. When sign-in is external it fails
// with a forbidden not-granted error.
//
// A wrong invite code is not rolled back: the wrong-code attempt is committed. It
// increments the failed-attempt count of every open invite addressed to that email;
// at 5 attempts that invite is revoked and an alert is raised to its creator.
func SignUp(ctx context.Context, system System[Principal], args SignUpArgs) (AccessToken, error) {
	deps, err := installedForBuiltinAuth("signUp")
	if err != nil {
		return AccessToken{}, err
	}
	pending, err := newRegistration(deps, args)
	if err != nil {
		return AccessToken{}, err
	}
	var outcome registrationOutcome
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var registered error
		outcome, registered = registerUser(ctx, tx, deps, pending)
		return registered
	}, golem.RetryConflicts(identityConflictRetries))
	if err != nil {
		return AccessToken{}, err
	}
	if outcome.refused != nil {
		return AccessToken{}, outcome.refused
	}
	return issueAccessToken(deps, outcome.userID, initialCredentialVersion)
}

// registrationOutcome is the new user's id, or the refusal that stopped registration.
type registrationOutcome struct {
	userID  golem.UUID
	refused error
}

// registerUser creates the user inside the transaction: as admin when no user exists,
// otherwise as member after admitting and claiming an invite. An invite refusal is
// returned in the outcome rather than as an error so recorded wrong-code attempts
// survive the transaction.
func registerUser(ctx context.Context, system *SystemTx[Principal], deps Dependencies, pending registration) (registrationOutcome, error) {
	existing, err := system.Users.Count(ctx)
	if err != nil {
		return registrationOutcome{}, err
	}
	if existing == 0 {
		userID, err := createUser(ctx, system, pending, RoleAdmin)
		return registrationOutcome{userID: userID}, err
	}
	admitted, err := admitInvite(ctx, system, deps, pending)
	if err != nil || admitted.refused != nil {
		return registrationOutcome{refused: admitted.refused}, err
	}
	userID, err := createUser(ctx, system, pending, RoleMember)
	if err != nil {
		return registrationOutcome{}, err
	}
	return registrationOutcome{userID: userID}, claimInvite(ctx, system, deps.Now(), admitted.inviteID, userID)
}

// createUser inserts the user with the role and ensures its built-in categories. It
// refuses an email already in use and a taken username.
func createUser(ctx context.Context, system *SystemTx[Principal], pending registration, role Role) (golem.UUID, error) {
	if err := requireEmailAvailable(ctx, system.Users, "signUp", pending.email, golem.UUID{}); err != nil {
		return golem.UUID{}, err
	}
	row, err := system.Users.Create(ctx, Users.Create(
		Users.Username.Create(pending.username),
		Users.System().Email.Create(pending.email),
		Users.System().PasswordHash.Create(pending.passwordHash),
		Users.System().Role.Create(role),
	), Users.Select(Users.ID))
	return createdUserID(ctx, system, row, err)
}

// createdUserID turns the result of a user insert into the new id and ensures the
// built-in categories; a golem conflict means the username is taken.
func createdUserID(ctx context.Context, system *SystemTx[Principal], row golem.Row[User], err error) (golem.UUID, error) {
	if errors.Is(err, golem.CodeConflict) {
		return golem.UUID{}, refuseUsernameTaken(err)
	}
	if err != nil {
		return golem.UUID{}, err
	}
	id, ok := golem.Value(row, Users.ID).Get()
	if !ok {
		return golem.UUID{}, errors.New("created user row does not carry its id")
	}
	if err = EnsureBuiltinCategories(ctx, system, id); err != nil {
		return golem.UUID{}, err
	}
	return id, nil
}

// userFinder is the read capability emailHolder needs from a user store.
type userFinder interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[User]) (golem.Row[User], bool, error)
}

// emailHolder returns the id of the user holding the email, if any.
func emailHolder(ctx context.Context, users userFinder, email string) (golem.UUID, bool, error) {
	holder, found, err := users.FindFirst(ctx,
		Users.Where(Users.Email.Compare(golem.DefaultComparison()).Eq(email)),
		Users.Select(Users.ID),
	)
	if err != nil || !found {
		return golem.UUID{}, false, err
	}
	holderID, _ := golem.Value(holder, Users.ID).Get()
	return holderID, true, nil
}

// requireEmailAvailable refuses with EMAIL_TAKEN when a user other than except holds
// the email.
func requireEmailAvailable(ctx context.Context, users userFinder, operation, email string, except golem.UUID) error {
	holderID, held, err := emailHolder(ctx, users, email)
	if err != nil || !held || holderID == except {
		return err
	}
	return refuseEmailTaken(operation)
}

// claimInvite marks the open invite as used by the user, refusing INVITE_USED when it
// was claimed or closed in the meantime.
func claimInvite(ctx context.Context, system *SystemTx[Principal], now time.Time, inviteID, userID golem.UUID) error {
	claimed, err := system.Invites.UpdateMany(ctx,
		Invites.ID.Eq(inviteID).And(openInvites(now)),
		Invites.UpdateMany(Invites.System().UsedBy.Set(userID), Invites.System().UsedAt.Set(now)),
	)
	if err != nil {
		return err
	}
	if claimed != 1 {
		return refuseInviteUsed(nil)
	}
	return nil
}

// Login checks a username and password and returns a session token carrying the
// account's credential version. It fails with INVALID_CREDENTIALS for an unknown
// user or wrong password. When sign-in is external it fails with a forbidden
// not-granted error instead.
func Login(ctx context.Context, system System[Principal], args LoginArgs) (AccessToken, error) {
	deps, err := installedForBuiltinAuth("login")
	if err != nil {
		return AccessToken{}, err
	}
	account, err := authenticateAccount(ctx, system, args.Username, args.Password)
	if err != nil {
		return AccessToken{}, err
	}
	return issueAccessToken(deps, account.id, account.credentialVersion)
}

// AuthenticatePassword checks a username and password and returns the user id, with
// the same refusals as Login but without issuing a token.
func AuthenticatePassword(ctx context.Context, system System[Principal], username, password string) (golem.UUID, error) {
	account, err := authenticateAccount(ctx, system, username, password)
	return account.id, err
}

// authenticateAccount looks up the account and verifies the password, spending the
// same hashing work whether or not the account exists.
func authenticateAccount(ctx context.Context, system System[Principal], username, password string) (loginAccount, error) {
	deps, err := installedForBuiltinAuth("login")
	if err != nil {
		return loginAccount{}, err
	}
	account, err := lookupAccount(ctx, system, username)
	if err != nil {
		return loginAccount{}, err
	}
	if !deps.Passwords.Verify(account.passwordHash, account.found, password) {
		return loginAccount{}, refuseInvalidCredentials(nil)
	}
	return account, nil
}

// loginAccount is the account data a login check needs; found is false for an unknown
// username.
type loginAccount struct {
	id                golem.UUID
	passwordHash      string
	credentialVersion int32
	found             bool
}

// lookupAccount finds the account by normalised username; an unusable username counts
// as not found.
func lookupAccount(ctx context.Context, system System[Principal], username string) (loginAccount, error) {
	normalized, err := credential.NormalizeUsername(username)
	if err != nil {
		return loginAccount{}, nil
	}
	user, found, err := system.Users.FindFirst(ctx,
		Users.Where(Users.Username.Eq(normalized)),
		Users.Select(Users.ID, Users.PasswordHash, Users.CredentialVersion),
	)
	if err != nil || !found {
		return loginAccount{}, err
	}
	account := loginAccount{found: true}
	account.id, _ = golem.Value(user, Users.ID).Get()
	account.passwordHash, _ = golem.Value(user, Users.PasswordHash).Get()
	account.credentialVersion, _ = golem.Value(user, Users.CredentialVersion).Get()
	return account, nil
}

// issueAccessToken signs a session token for the user and credential version.
func issueAccessToken(deps Dependencies, userID golem.UUID, credentialVersion int32) (AccessToken, error) {
	token, err := deps.Tokens.Issue(userID.String(), credentialVersion)
	if err != nil {
		return AccessToken{}, err
	}
	return AccessToken{Token: token.Value, ExpiresAt: token.ExpiresAt}, nil
}

// issueExternalSessionToken signs a session token that remembers when the external
// sign-in happened so the session cannot outlive the configured maximum age.
func issueExternalSessionToken(deps Dependencies, userID golem.UUID, credentialVersion int32, signedInAt time.Time) (AccessToken, error) {
	token, err := deps.Tokens.IssueExternalSession(userID.String(), credentialVersion, signedInAt, deps.Auth.SessionMaxAge)
	if err != nil {
		return AccessToken{}, err
	}
	return AccessToken{Token: token.Value, ExpiresAt: token.ExpiresAt}, nil
}

// RenewBrowserSession issues a replacement token when the principal holds a browser
// JWT whose renewal is due. It returns the token and whether it extends the current
// expiry; for any other credential, or when renewal is not due, it returns false.
func RenewBrowserSession(deps Dependencies, principal Principal, credential Credential) (AccessToken, bool, error) {
	if principal.Credential != CredentialJWT || !deps.Tokens.RenewalDue(credential.ExpiresAt) {
		return AccessToken{}, false, nil
	}
	token, err := renewedSessionToken(deps, principal, credential)
	if err != nil {
		return AccessToken{}, false, err
	}
	return token, token.ExpiresAt.After(credential.ExpiresAt), nil
}

// renewedSessionToken signs the replacement token, keeping the external sign-in time
// when the session came from single sign-on.
func renewedSessionToken(deps Dependencies, principal Principal, credential Credential) (AccessToken, error) {
	if credential.ExternalSignInAt.IsZero() {
		return issueAccessToken(deps, principal.UserID, principal.CredentialVersion)
	}
	return issueExternalSessionToken(deps, principal.UserID, principal.CredentialVersion, credential.ExternalSignInAt)
}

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
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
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

// userReturned selects the user fields returned to clients, never the password hash.
func userReturned() golem.Projection[User] {
	return Users.Select(Users.ID, Users.Username, Users.Email, Users.Role, Users.CreatedAt, Users.UpdatedAt)
}

// Viewer returns the calling user's account, or nil when the caller is not
// authenticated.
func Viewer(ctx context.Context, caller *Caller[Principal], _ ViewerArgs) (*golem.Row[User], error) {
	actor := golem.ActorFrom[Actor](ctx)
	if !actor.Authenticated {
		return nil, nil
	}
	user, found, err := caller.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(actor.UserID)), userReturned())
	if err != nil || !found {
		return nil, err
	}
	return &user, nil
}

// SetMyEmail changes the caller's email and returns the updated user. It needs a
// read-write credential and built-in sign-in. It refuses an invalid email and an
// email used by another account.
func SetMyEmail(ctx context.Context, caller *Caller[Principal], args SetMyEmailArgs) (golem.Row[User], error) {
	if err := requireWritable(ctx, "setMyEmail"); err != nil {
		return golem.Row[User]{}, err
	}
	if _, err := installedForBuiltinAuth("setMyEmail"); err != nil {
		return golem.Row[User]{}, err
	}
	email, err := NormalizeEmail(args.Email)
	if err != nil {
		return golem.Row[User]{}, refuseInvalidEmail("setMyEmail", err)
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var user golem.Row[User]
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		system := SystemEscape(tx)
		if err := requireEmailAvailable(ctx, system.Users, "setMyEmail", email, userID); err != nil {
			return err
		}
		if _, err := system.Users.Update(ctx, Users.ByID.Value(userID), Users.Update(Users.System().Email.Set(email)), Users.Select(Users.ID)); err != nil {
			return err
		}
		var read error
		user, read = tx.Users.FindUnique(ctx, Users.ByID.Value(userID), userReturned())
		return read
	}, golem.RetryConflicts(identityConflictRetries))
	return user, err
}

// SetupStatus tells any caller, including an anonymous one, what the sign-in screen
// needs: whether the first admin must still be created (built-in sign-in and no
// users), whether mail is configured, the auth mode, and the external provider's
// sign-in and sign-out URLs and name when set.
func SetupStatus(ctx context.Context, caller *Caller[Principal], _ SetupStatusArgs) (SetupStatusResult, error) {
	deps, err := installed()
	if err != nil {
		return SetupStatusResult{}, err
	}
	var status SetupStatusResult
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		system := SystemEscape(tx)
		users, err := system.Users.Count(ctx)
		if err != nil {
			return err
		}
		mailSettings, err := system.MailSettingses.Count(ctx)
		if err != nil {
			return err
		}
		status = SetupStatusResult{NeedsAdmin: deps.Auth.Builtin() && users == 0, MailConfigured: mailSettings > 0, AuthMode: string(deps.Auth.Mode)}
		status.SignInURL = optionalText(deps.Auth.SignInURL)
		status.SignOutURL = optionalText(deps.Auth.SignOutURL)
		status.ProviderName = optionalText(deps.Auth.ProviderName)
		return nil
	})
	return status, err
}

// optionalText returns a pointer to the text, or nil when it is empty.
func optionalText(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
