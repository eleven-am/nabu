package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/config"
)

// ExternalSurface names the entry point an external identity signs in through. It
// decides whether an assertion without scopes is accepted.
type ExternalSurface string

const (
	// SurfaceAPI is the HTTP/GraphQL API surface. Profiles with the unscoped
	// session fallback grant read-write here.
	SurfaceAPI ExternalSurface = "api"
	// SurfaceMCP is the MCP surface; an assertion must carry the configured read or
	// write scope.
	SurfaceMCP ExternalSurface = "mcp"
)

const (
	noPasswordHash           = ""
	externalUsernameFallback = "user"
	externalSuffixHexLength  = 6
)

var (
	// ErrExternalAccessDenied wraps every refusal of an external identity: missing
	// issuer or subject, a service identity, a missing required group, no granted scope,
	// no usable email (SignInExternal only), an email linked to another identity, or no
	// free username.
	ErrExternalAccessDenied = errors.New("external identity is not permitted to use nabu")
	// ErrExternalIdentityUnknown is returned by SignInKnownExternal when no user is linked
	// to the identity.
	ErrExternalIdentityUnknown = errors.New("external identity has not signed in to nabu")
)

// ExternalIdentity is the verified assertion about a person or service from the
// external identity provider: who they are (Issuer and Subject), their email and
// whether it is verified, display name, group memberships (GroupsStated says whether
// the assertion listed groups at all), granted scopes, and whether it is a Machine
// identity. BrowserSession identifies a verified browser session. Unscoped permits
// the browser API fallback for a session without a recognized scope. ValidUntil is
// the expiry of the assertion or token itself.
type ExternalIdentity struct {
	Issuer         string
	Subject        string
	Email          string
	EmailVerified  bool
	Name           string
	Groups         []string
	GroupsStated   bool
	Scopes         []string
	Unscoped       bool
	BrowserSession bool
	Machine        bool
	ValidUntil     time.Time
}

// denyExternal builds an ErrExternalAccessDenied with a formatted reason.
func denyExternal(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrExternalAccessDenied, fmt.Sprintf(format, args...))
}

// externalAdmission is the outcome of admitting an identity: the scope it may use and
// a role when assigned by policy, and whether to save it on the user.
type externalAdmission struct {
	identity       ExternalIdentity
	scope          Scope
	role           Role
	syncRole       bool
	roleFromScopes bool
}

// externalSignIn is an admission plus the identity's normalised email.
type externalSignIn struct {
	externalAdmission
	email string
}

// SignInExternal admits an external identity and returns the Principal for its nabu
// user, creating or linking the user when needed. It is called by the System
// after the assertion was verified.
//
// In one transaction it finds the user linked to the issuer and subject; failing that,
// for a verified email it adopts an existing unlinked user with that email. It then
// links the identity, adopts a verified email when free, and applies the role
// assigned by policy. An unknown identity gets a new user with no password and the
// assigned role. Providers that leave roles to the store use the first-user admin default.
//
// It fails with ErrExternalAccessDenied when the identity is not admitted or its email
// belongs to an account linked to a different identity, and with a golem conflict
// error when the transaction keeps conflicting.
func SignInExternal(ctx context.Context, system System[Principal], deps Dependencies, identity ExternalIdentity, surface ExternalSurface) (Principal, error) {
	admission, err := admitExternal(deps.Auth, identity, surface)
	if err != nil {
		return Principal{}, err
	}
	return signInExternal(ctx, system, admission)
}

// SignInAdmittedExternal links or creates the user for an externally admitted identity
// and gives its principal the scope already granted by the caller's admission policy.
func SignInAdmittedExternal(ctx context.Context, system System[Principal], auth config.Auth, identity ExternalIdentity, scope Scope) (Principal, error) {
	if err := requireEligible(identity); err != nil {
		return Principal{}, err
	}
	if scope != ScopeRead && scope != ScopeReadWrite {
		return Principal{}, denyExternal("invalid admitted scope %q", scope)
	}
	return signInExternal(ctx, system, externalAdmissionFor(auth, identity, scope, SurfaceAPI))
}

func signInExternal(ctx context.Context, system System[Principal], admission externalAdmission) (Principal, error) {
	email, err := NormalizeEmail(admission.identity.Email)
	if err != nil {
		return Principal{}, denyExternal("the identity carries no usable email: %v", err)
	}
	signIn := externalSignIn{externalAdmission: admission, email: email}
	var userID golem.UUID
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var resolved error
		userID, resolved = resolveExternalUser(ctx, tx, signIn)
		return resolved
	}, golem.RetryConflicts(identityConflictRetries))
	if err != nil {
		return Principal{}, err
	}
	return admission.principal(userID), nil
}

// SignInKnownExternal admits an external identity that must already be linked to a
// user and returns that user's Principal. It never creates or links users; it only
// refreshes the account role when authorized by the identity policy.
//
// It fails with ErrExternalAccessDenied when the identity is not admitted and with
// ErrExternalIdentityUnknown when no user is linked to it.
func SignInKnownExternal(ctx context.Context, system System[Principal], deps Dependencies, identity ExternalIdentity, surface ExternalSurface) (Principal, error) {
	admission, err := admitExternal(deps.Auth, identity, surface)
	if err != nil {
		return Principal{}, err
	}
	var userID golem.UUID
	err = system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		user, found, err := findExternalUser(ctx, tx, linkedTo(identity))
		if err != nil {
			return err
		}
		if !found {
			return ErrExternalIdentityUnknown
		}
		userID = user.id
		return updateExternalUser(ctx, tx, user.id, admission.roleChanges(user.role))
	}, golem.RetryConflicts(identityConflictRetries))
	if err != nil {
		return Principal{}, err
	}
	return admission.principal(userID), nil
}

// admitExternal decides whether an identity may sign in on a surface: it must be
// eligible, hold any group the profile requires, and carry a scope. It returns the
// scope and any assigned role, or ErrExternalAccessDenied.
func admitExternal(auth config.Auth, identity ExternalIdentity, surface ExternalSurface) (externalAdmission, error) {
	scope, err := externalScope(auth, identity, surface)
	if err != nil {
		return externalAdmission{}, err
	}
	if err = requireEligible(identity); err != nil {
		return externalAdmission{}, err
	}
	if err = requireRequiredGroup(auth, identity); err != nil {
		return externalAdmission{}, err
	}
	return externalAdmissionFor(auth, identity, scope, surface), nil
}

// externalAdmissionFor assigns the isis request role from scopes, or the legacy
// account role from groups. Only a browser session refreshes the saved isis role.
func externalAdmissionFor(auth config.Auth, identity ExternalIdentity, scope Scope, surface ExternalSurface) externalAdmission {
	admission := externalAdmission{identity: identity, scope: scope}
	if auth.IsisProxy() {
		admission.role = RoleMember
		admission.roleFromScopes = true
		admission.syncRole = surface == SurfaceAPI && identity.BrowserSession
		if admission.syncRole && scope == ScopeReadWrite && hasBrowserAdminScopes(auth, identity) {
			admission.role = RoleAdmin
		}
		return admission
	}
	admission.role = assignedRole(auth, identity)
	admission.syncRole = admission.role != "" && identity.GroupsStated
	return admission
}

// hasBrowserAdminScopes checks both configured browser scopes in the credential.
func hasBrowserAdminScopes(auth config.Auth, identity ExternalIdentity) bool {
	return auth.BrowserAdminScope != "" && auth.BrowserWriteScope != "" &&
		slices.Contains(identity.Scopes, auth.BrowserAdminScope) && slices.Contains(identity.Scopes, auth.BrowserWriteScope)
}

// principal builds a principal carrying the admitted scope and any scope-assigned role.
func (a externalAdmission) principal(userID golem.UUID) Principal {
	principal := Principal{UserID: userID, Scope: a.scope, Authenticated: true, Credential: CredentialExternal}
	if a.roleFromScopes {
		principal.scopeRole = a.role
	}
	return principal
}

// roleChanges returns the update for a sign-in authorized to refresh the saved role.
func (a externalAdmission) roleChanges(current Role) []golem.UpdateValue[User] {
	if !a.syncRole || current == a.role {
		return nil
	}
	return []golem.UpdateValue[User]{Users.System().Role.Set(a.role)}
}

// externalScope maps the assertion's scopes to an access scope: the write scope gives
// read-write, and the read scope gives read. Profiles with the unscoped session
// fallback grant API read-write in that case.
func externalScope(auth config.Auth, identity ExternalIdentity, surface ExternalSurface) (Scope, error) {
	switch {
	case slices.Contains(identity.Scopes, auth.WriteScope):
		return ScopeReadWrite, nil
	case slices.Contains(identity.Scopes, auth.ReadScope):
		return ScopeRead, nil
	case identity.Unscoped && surface == SurfaceAPI && !auth.IsisProxy():
		return ScopeReadWrite, nil
	default:
		return "", denyExternal("the assertion grants neither %q nor %q", auth.ReadScope, auth.WriteScope)
	}
}

// assignedRole returns the role the identity's groups assign (admin inside the admin
// group, member otherwise). An empty role leaves the account role up to the store.
func assignedRole(auth config.Auth, identity ExternalIdentity) Role {
	switch {
	case auth.AdminGroup == "":
		return ""
	case slices.Contains(identity.Groups, auth.AdminGroup):
		return RoleAdmin
	default:
		return RoleMember
	}
}

// requireEligible rejects identities without issuer and subject and service identities.
func requireEligible(identity ExternalIdentity) error {
	if identity.Issuer == "" || identity.Subject == "" {
		return denyExternal("the identity has no issuer and subject")
	}
	if identity.Machine {
		return denyExternal("service identities cannot sign in")
	}
	return nil
}

// requireRequiredGroup enforces the group required by profiles that use group admission.
func requireRequiredGroup(auth config.Auth, identity ExternalIdentity) error {
	if !auth.IsisProxy() && auth.RequiredGroup != "" && !slices.Contains(identity.Groups, auth.RequiredGroup) {
		return denyExternal("the identity is not in group %q", auth.RequiredGroup)
	}
	return nil
}

// StartExternalBrowserSession issues a browser session token for a user who has just
// signed in externally. It reads the user's current credential version, so a later
// sign-out-everywhere invalidates the token. It fails with ErrCredentialRejected
// when the user does not exist.
func StartExternalBrowserSession(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID) (AccessToken, error) {
	user, found, err := system.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(userID)), Users.Select(Users.CredentialVersion))
	if err != nil {
		return AccessToken{}, err
	}
	if !found {
		return AccessToken{}, fmt.Errorf("%w: unknown user", ErrCredentialRejected)
	}
	version, _ := golem.Value(user, Users.CredentialVersion).Get()
	return issueExternalSessionToken(deps, userID, version, deps.Now())
}

// externalUser is the part of a user row that external sign-in needs.
type externalUser struct {
	id          golem.UUID
	email       string
	role        Role
	hasIdentity bool
}

// resolveExternalUser finds the user for a sign-in or creates one, inside the caller's
// transaction. Lookup is by linked identity, then by verified email; an email held by
// a user already linked to another identity is denied.
func resolveExternalUser(ctx context.Context, tx *SystemTx[Principal], signIn externalSignIn) (golem.UUID, error) {
	identity := signIn.identity
	user, found, err := findExternalUser(ctx, tx, linkedTo(identity))
	if err != nil {
		return golem.UUID{}, err
	}
	if !found && identity.EmailVerified {
		user, found, err = findExternalUser(ctx, tx, Users.Email.Compare(golem.DefaultComparison()).Eq(signIn.email))
		if err != nil {
			return golem.UUID{}, err
		}
		if found && user.hasIdentity {
			return golem.UUID{}, denyExternal("the email belongs to an account linked to a different identity")
		}
	}
	if !found {
		return createExternalUser(ctx, tx, signIn)
	}
	return user.id, syncExternalUser(ctx, tx, user, signIn)
}

// linkedTo matches the user linked to the identity's issuer and subject.
func linkedTo(identity ExternalIdentity) golem.Predicate[User] {
	return Users.ExternalIssuer.Eq(identity.Issuer).And(Users.ExternalSubject.Eq(identity.Subject))
}

// findExternalUser returns the first user matching the predicate, with its id, email,
// role and whether it is linked to an external identity.
func findExternalUser(ctx context.Context, tx *SystemTx[Principal], matches golem.Predicate[User]) (externalUser, bool, error) {
	row, found, err := tx.Users.FindFirst(ctx, Users.Where(matches),
		Users.Select(Users.ID, Users.Email, Users.Role, Users.ExternalSubject))
	if err != nil || !found {
		return externalUser{}, false, err
	}
	user := externalUser{}
	user.id, _ = golem.Value(row, Users.ID).Get()
	user.email, _ = golem.Value(row, Users.Email).Get()
	user.role, _ = golem.Value(row, Users.Role).Get()
	_, user.hasIdentity = golem.Value(row, Users.ExternalSubject).Get()
	return user, true, nil
}

// syncExternalUser brings an existing user up to date with the identity: it links an
// unlinked user, adopts the verified email when no other user holds it, and applies
// the role change.
func syncExternalUser(ctx context.Context, tx *SystemTx[Principal], user externalUser, signIn externalSignIn) error {
	changes := []golem.UpdateValue[User]{}
	if !user.hasIdentity {
		changes = append(changes,
			Users.System().ExternalIssuer.Set(signIn.identity.Issuer),
			Users.System().ExternalSubject.Set(signIn.identity.Subject))
	}
	if signIn.identity.EmailVerified && user.email != signIn.email {
		available, err := emailAvailable(ctx, tx, signIn.email, user.id)
		if err != nil {
			return err
		}
		if available {
			changes = append(changes, Users.System().Email.Set(signIn.email))
		}
	}
	return updateExternalUser(ctx, tx, user.id, append(changes, signIn.roleChanges(user.role)...))
}

// updateExternalUser applies the changes to the user; with none it does nothing.
func updateExternalUser(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, changes []golem.UpdateValue[User]) error {
	if len(changes) == 0 {
		return nil
	}
	_, err := tx.Users.Update(ctx, Users.ByID.Value(userID), Users.Update(changes[0], changes[1:]...), Users.Select(Users.ID))
	return err
}

// emailAvailable reports whether the email is unused or held by the given user.
func emailAvailable(ctx context.Context, tx *SystemTx[Principal], email string, except golem.UUID) (bool, error) {
	holder, held, err := emailHolder(ctx, tx.Users, email)
	return err == nil && (!held || holder == except), err
}

// createExternalUser creates a passwordless user linked to the identity with a derived
// username and the resolved role, storing the email only when verified. It returns a
// denial when that email is already taken.
func createExternalUser(ctx context.Context, tx *SystemTx[Principal], signIn externalSignIn) (golem.UUID, error) {
	username, err := availableExternalUsername(ctx, tx, signIn.identity)
	if err != nil {
		return golem.UUID{}, err
	}
	role, err := newExternalUserRole(ctx, tx, signIn)
	if err != nil {
		return golem.UUID{}, err
	}
	fields := []golem.CreateValue[User]{
		Users.Username.Create(username),
		Users.System().PasswordHash.Create(noPasswordHash),
		Users.System().Role.Create(role),
		Users.System().ExternalIssuer.Create(signIn.identity.Issuer),
		Users.System().ExternalSubject.Create(signIn.identity.Subject),
	}
	if signIn.identity.EmailVerified {
		if err = requireEmailAvailable(ctx, tx.Users, "signInExternal", signIn.email, golem.UUID{}); err != nil {
			return golem.UUID{}, denyExternal("the email is already in use by another account")
		}
		fields = append(fields, Users.System().Email.Create(signIn.email))
	}
	row, err := tx.Users.Create(ctx, Users.Create(fields...), Users.Select(Users.ID))
	if errors.Is(err, golem.CodeConflict) {
		return golem.UUID{}, err
	}
	return createdUserID(ctx, tx, row, err)
}

// newExternalUserRole uses the assigned role, with the first-user admin default for
// providers that leave roles to the store.
func newExternalUserRole(ctx context.Context, tx *SystemTx[Principal], signIn externalSignIn) (Role, error) {
	if signIn.role != "" {
		return signIn.role, nil
	}
	existing, err := tx.Users.Count(ctx)
	if err != nil || existing > 0 {
		return RoleMember, err
	}
	return RoleAdmin, nil
}

// availableExternalUsername returns the derived username, or that name with a short
// hash of the identity as suffix when taken; if both are taken it denies the sign-in.
func availableExternalUsername(ctx context.Context, tx *SystemTx[Principal], identity ExternalIdentity) (string, error) {
	base := externalUsernameBase(identity)
	digest := sha256.Sum256([]byte(identity.Issuer + "\x00" + identity.Subject))
	suffix := "-" + hex.EncodeToString(digest[:])[:externalSuffixHexLength]
	for _, candidate := range []string{base, truncatedUsername(base, len(suffix)) + suffix} {
		_, taken, err := tx.Users.FindFirst(ctx, Users.Where(Users.Username.Eq(candidate)), Users.Select(Users.ID))
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", denyExternal("no free username could be derived for the identity")
}

// externalUsernameBase derives a username from the email's local part, else the display
// name, else "user".
func externalUsernameBase(identity ExternalIdentity) string {
	local, _, _ := strings.Cut(identity.Email, "@")
	for _, source := range []string{local, identity.Name} {
		if base := sanitizedUsername(source); len(base) >= 3 {
			return truncatedUsername(base, 0)
		}
	}
	return externalUsernameFallback
}

// sanitizedUsername lowercases the text, keeps letters, digits, dot, underscore and
// hyphen, turns spaces and plus into hyphens, and drops everything else.
func sanitizedUsername(raw string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			out.WriteRune(r)
		case r == ' ' || r == '+':
			out.WriteRune('-')
		}
	}
	return out.String()
}

// truncatedUsername cuts the name so that it plus reserved bytes fits the username limit.
func truncatedUsername(name string, reserved int) string {
	const maxUsernameBytes = 64
	limit := maxUsernameBytes - reserved
	if len(name) > limit {
		return name[:limit]
	}
	return name
}
