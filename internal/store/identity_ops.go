package store

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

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
