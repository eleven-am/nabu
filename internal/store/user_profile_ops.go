package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// userReturned selects the user fields returned to clients, never the password hash.
func userReturned() golem.Projection[User] {
	return Users.Select(Users.ID, Users.Username, Users.Email, Users.Role, Users.CreatedAt, Users.UpdatedAt)
}

// Viewer returns the calling user's account with its effective role, or nil when
// the caller is unauthenticated.
func Viewer(ctx context.Context, caller *Caller[Principal], _ ViewerArgs) (*golem.Row[User], error) {
	actor := golem.ActorFrom[Actor](ctx)
	if !actor.Authenticated {
		return nil, nil
	}
	user, found, err := caller.Users.FindFirst(ctx, Users.Where(Users.ID.Eq(actor.UserID)), userReturned())
	if err != nil || !found {
		return nil, err
	}
	if actor.roleFromScopes {
		if saved, ok := golem.Value(user, Users.Role).Get(); ok && saved != actor.Role {
			return viewerWithRole(user, actor.Role)
		}
	}
	return &user, nil
}

// viewerWithRole substitutes the credential's effective role in the authorized
// viewer projection. It preserves the row identity and the other selected fields.
func viewerWithRole(user golem.Row[User], role Role) (*golem.Row[User], error) {
	source := golem.RuntimeModelRowFromTyped(user)
	roleField, _ := golem.FieldIdentity(Users.Role)
	projection, err := golem.FreezeFindFirst(GolemGeneratedUserDescriptor, userReturned())
	if err != nil {
		return nil, err
	}
	selected := projection.Selection()
	cells := make([]golem.RuntimeReadCell, 0, len(selected))
	for _, selection := range selected {
		field := selection.FieldID()
		if field == roleField {
			cells = append(cells, golem.RuntimePresentReadCell(field, role, nil))
			continue
		}
		value := golem.RuntimeTransportField(source, field)
		switch value.State() {
		case golem.ReadNull:
			cells = append(cells, golem.RuntimeNullReadCell(field))
		case golem.ReadPresent:
			present, _ := value.Get()
			cells = append(cells, golem.RuntimePresentReadCell(field, present, nil))
		}
	}
	row, err := golem.RuntimeModelReadRow(source.ModelID(), cells...)
	if err != nil {
		return nil, err
	}
	viewer, err := golem.RuntimeTypedReadRow(GolemGeneratedUserDescriptor,
		golem.RuntimeModelRowWithIdentity(row, golem.RuntimeTypedRowIdentity(user)))
	if err != nil {
		return nil, err
	}
	return &viewer, nil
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
