package store

import (
	"context"
	"errors"

	"github.com/eleven-am/golem/go/golem"
)

// userReturned selects the user fields returned to clients, never the password hash.
func userReturned() golem.Projection[User] {
	return Users.Select(Users.ID, Users.Username, Users.Email, Users.Role, Users.CreatedAt, Users.UpdatedAt)
}

// Viewer returns the calling user's account, or nil for an unauthenticated caller.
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

// DefineGraphQL exposes the role effective for the current credential alongside the saved account role.
func (User) DefineGraphQL(graphql *golem.GraphQLModel[User]) {
	golem.ComputedField(graphql, "effectiveRole", golem.GraphQLEnum[Role]().NonNull(), User{}.EffectiveRole,
		golem.Requires(Users.ID, Users.Role))
}

// UserEffectiveRoleArgs is empty because the role comes from the current credential and user.
type UserEffectiveRoleArgs struct{}

// EffectiveRole uses the GraphQL read scope's verified actor when the caller's
// account role was assigned by admission. It otherwise returns the authorized saved role.
func (User) EffectiveRole(ctx context.Context, _ *ReadScope[Principal], row golem.Row[User], _ UserEffectiveRoleArgs) (Role, error) {
	actor := golem.ActorFrom[Actor](ctx)
	userID, found := golem.Value(row, Users.ID).Get()
	if actor.roleFromScopes && found && actor.UserID == userID {
		return actor.Role, nil
	}
	role, found := golem.Value(row, Users.Role).Get()
	if !found {
		return "", errors.New("the user row has no role")
	}
	return role, nil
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
