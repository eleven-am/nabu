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

type ExternalSurface string

const (
	SurfaceAPI ExternalSurface = "api"
	SurfaceMCP ExternalSurface = "mcp"
)

const (
	noPasswordHash           = ""
	externalUsernameFallback = "user"
	externalSuffixHexLength  = 6
)

var (
	ErrExternalAccessDenied    = errors.New("external identity is not permitted to use nabu")
	ErrExternalIdentityUnknown = errors.New("external identity has not signed in to nabu")
)

type ExternalIdentity struct {
	Issuer        string
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Groups        []string
	GroupsStated  bool
	Scopes        []string
	Unscoped      bool
	Machine       bool
	ValidUntil    time.Time
}

func denyExternal(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrExternalAccessDenied, fmt.Sprintf(format, args...))
}

type externalAdmission struct {
	identity       ExternalIdentity
	scope          Scope
	role           Role
	roleConfigured bool
}

type externalSignIn struct {
	externalAdmission
	email string
}

func SignInExternal(ctx context.Context, system System[Principal], deps Dependencies, identity ExternalIdentity, surface ExternalSurface) (Principal, error) {
	admission, err := admitExternal(deps.Auth, identity, surface)
	if err != nil {
		return Principal{}, err
	}
	email, err := NormalizeEmail(identity.Email)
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
	role, roleConfigured := assignedRole(auth, identity)
	return externalAdmission{identity: identity, scope: scope, role: role, roleConfigured: roleConfigured}, nil
}

func (a externalAdmission) principal(userID golem.UUID) Principal {
	return Principal{UserID: userID, Scope: a.scope, Authenticated: true, Credential: CredentialExternal}
}

func (a externalAdmission) roleChanges(current Role) []golem.UpdateValue[User] {
	if !a.roleConfigured || !a.identity.GroupsStated || current == a.role {
		return nil
	}
	return []golem.UpdateValue[User]{Users.System().Role.Set(a.role)}
}

func externalScope(auth config.Auth, identity ExternalIdentity, surface ExternalSurface) (Scope, error) {
	switch {
	case slices.Contains(identity.Scopes, auth.WriteScope):
		return ScopeReadWrite, nil
	case slices.Contains(identity.Scopes, auth.ReadScope):
		return ScopeRead, nil
	case identity.Unscoped && surface == SurfaceAPI:
		return ScopeReadWrite, nil
	default:
		return "", denyExternal("the assertion grants neither %q nor %q", auth.ReadScope, auth.WriteScope)
	}
}

func assignedRole(auth config.Auth, identity ExternalIdentity) (Role, bool) {
	switch {
	case auth.AdminGroup == "":
		return "", false
	case slices.Contains(identity.Groups, auth.AdminGroup):
		return RoleAdmin, true
	default:
		return RoleMember, true
	}
}

func requireEligible(identity ExternalIdentity) error {
	if identity.Issuer == "" || identity.Subject == "" {
		return denyExternal("the identity has no issuer and subject")
	}
	if identity.Machine {
		return denyExternal("service identities cannot sign in")
	}
	return nil
}

func requireRequiredGroup(auth config.Auth, identity ExternalIdentity) error {
	if auth.RequiredGroup != "" && !slices.Contains(identity.Groups, auth.RequiredGroup) {
		return denyExternal("the identity is not in group %q", auth.RequiredGroup)
	}
	return nil
}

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

type externalUser struct {
	id          golem.UUID
	email       string
	role        Role
	hasIdentity bool
}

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

func linkedTo(identity ExternalIdentity) golem.Predicate[User] {
	return Users.ExternalIssuer.Eq(identity.Issuer).And(Users.ExternalSubject.Eq(identity.Subject))
}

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

func updateExternalUser(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, changes []golem.UpdateValue[User]) error {
	if len(changes) == 0 {
		return nil
	}
	_, err := tx.Users.Update(ctx, Users.ByID.Value(userID), Users.Update(changes[0], changes[1:]...), Users.Select(Users.ID))
	return err
}

func emailAvailable(ctx context.Context, tx *SystemTx[Principal], email string, except golem.UUID) (bool, error) {
	holder, held, err := emailHolder(ctx, tx.Users, email)
	return err == nil && (!held || holder == except), err
}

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

func newExternalUserRole(ctx context.Context, tx *SystemTx[Principal], signIn externalSignIn) (Role, error) {
	if signIn.roleConfigured {
		return signIn.role, nil
	}
	existing, err := tx.Users.Count(ctx)
	if err != nil || existing > 0 {
		return RoleMember, err
	}
	return RoleAdmin, nil
}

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

func externalUsernameBase(identity ExternalIdentity) string {
	local, _, _ := strings.Cut(identity.Email, "@")
	for _, source := range []string{local, identity.Name} {
		if base := sanitizedUsername(source); len(base) >= 3 {
			return truncatedUsername(base, 0)
		}
	}
	return externalUsernameFallback
}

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

func truncatedUsername(name string, reserved int) string {
	const maxUsernameBytes = 64
	limit := maxUsernameBytes - reserved
	if len(name) > limit {
		return name[:limit]
	}
	return name
}
