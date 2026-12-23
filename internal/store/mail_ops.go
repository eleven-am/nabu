package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/notify/email"
)

const (
	mailSettingsID    int32 = 1
	mailSealOwner           = "mail_settings"
	maxMailHostLength       = 255
	maxMailUserLength       = 255
	maxMailPort             = 65535
	signUpPath              = "/signup"
	inviteQueryName         = "invite"
	mailDateLayout          = "2 January 2006"
)

var (
	// errMailNotConfigured reports that no mail settings row exists.
	errMailNotConfigured = errors.New("mail settings are not configured")
	errMailNoRecipient   = errors.New("the recipient has no email address")

	refuseInvalidMailHost    = refusal{"INVALID_MAIL_HOST", "updateMailSettings", "host", "host must be 1 to 255 characters"}.err
	refuseInvalidMailPort    = refusal{"INVALID_MAIL_PORT", "updateMailSettings", "port", "port must be between 1 and 65535"}.err
	refuseInvalidMailUser    = refusal{"INVALID_MAIL_USERNAME", "updateMailSettings", "username", "username must be at most 255 characters"}.err
	refuseInvalidFromAddress = refusal{"INVALID_FROM_ADDRESS", "updateMailSettings", "fromAddress", "fromAddress must be a valid email address"}.err
	refuseMailNotConfigured  = refusal{"MAIL_NOT_CONFIGURED", "sendTestEmail", "", "mail settings are not configured"}.err
	refuseNoAdminEmail       = refusal{"EMAIL_REQUIRED", "sendTestEmail", "", "set your email address before sending a test email"}.err
	refuseMailSendFailed     = refusal{"MAIL_SEND_FAILED", "sendTestEmail", "", "the test email could not be delivered; check the mail settings"}.err
)

// mailSettingsReader is the read capability the mail settings helpers need.
type mailSettingsReader interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[MailSettings]) (golem.Row[MailSettings], bool, error)
}

// mailSettingsReturned selects every mail settings column, including the sealed password.
func mailSettingsReturned() golem.Projection[MailSettings] {
	return MailSettingses.Select(
		MailSettingses.ID, MailSettingses.Host, MailSettingses.Port, MailSettingses.Username,
		MailSettingses.SealedPassword, MailSettingses.FromAddress, MailSettingses.Security, MailSettingses.UpdatedAt,
	)
}

// readMailSettings returns the single mail settings row, if configured.
func readMailSettings(ctx context.Context, settings mailSettingsReader) (golem.Row[MailSettings], bool, error) {
	return settings.FindFirst(ctx, MailSettingses.Where(golem.All[MailSettings]()), mailSettingsReturned())
}

// mailSettingsViewOf converts a row to the client view. The password is never
// exposed; only PasswordSet says whether one is stored. It fails with errIncompleteRow
// when a column is missing.
func mailSettingsViewOf(row golem.Row[MailSettings]) (MailSettingsView, error) {
	host, hostOK := golem.Value(row, MailSettingses.Host).Get()
	port, portOK := golem.Value(row, MailSettingses.Port).Get()
	username, usernameOK := golem.Value(row, MailSettingses.Username).Get()
	sealed, sealedOK := golem.Value(row, MailSettingses.SealedPassword).Get()
	from, fromOK := golem.Value(row, MailSettingses.FromAddress).Get()
	security, securityOK := golem.Value(row, MailSettingses.Security).Get()
	updatedAt, updatedOK := golem.Value(row, MailSettingses.UpdatedAt).Get()
	complete := hostOK && portOK && usernameOK && sealedOK && fromOK && securityOK && updatedOK
	if !complete {
		return MailSettingsView{}, errIncompleteRow
	}
	return MailSettingsView{
		Host: host, Port: port, Username: username, FromAddress: from,
		Security: security, PasswordSet: len(sealed) > 0, UpdatedAt: updatedAt,
	}, nil
}

// ViewMailSettings returns the mail server settings for an administrator, or nil when
// mail has not been configured. Other callers are refused as not granted.
func ViewMailSettings(ctx context.Context, caller *Caller[Principal], _ MailSettingsArgs) (*MailSettingsView, error) {
	if err := requireAdmin(ctx, "mailSettings"); err != nil {
		return nil, err
	}
	row, found, err := readMailSettings(ctx, caller.MailSettingses)
	if err != nil || !found {
		return nil, err
	}
	view, err := mailSettingsViewOf(row)
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// mailSettingsInput is the validated, normalised form of UpdateMailSettingsArgs.
type mailSettingsInput struct {
	host     string
	port     int32
	username string
	from     string
	security MailSecurity
}

// validatedMailSettings trims and checks the host (1 to 255 characters), port (1 to
// 65535), username (at most 255 characters) and normalises the from address. Each
// failure is a distinct input refusal.
func validatedMailSettings(args UpdateMailSettingsArgs) (mailSettingsInput, error) {
	host := strings.TrimSpace(args.Host)
	if host == "" || len(host) > maxMailHostLength {
		return mailSettingsInput{}, refuseInvalidMailHost(nil)
	}
	if args.Port < 1 || args.Port > maxMailPort {
		return mailSettingsInput{}, refuseInvalidMailPort(nil)
	}
	username := strings.TrimSpace(args.Username)
	if len(username) > maxMailUserLength {
		return mailSettingsInput{}, refuseInvalidMailUser(nil)
	}
	from, err := NormalizeEmail(args.FromAddress)
	if err != nil {
		return mailSettingsInput{}, refuseInvalidFromAddress(err)
	}
	return mailSettingsInput{host: host, port: args.Port, username: username, from: from, security: args.Security}, nil
}

// passwordChange says whether the stored mail password changes and the sealed value to
// store; an empty value clears it.
type passwordChange struct {
	changed bool
	sealed  []byte
}

// mailPasswordChange interprets the requested password: omitted leaves it unchanged;
// null or an empty string clears it; any other value is sealed for storage.
func mailPasswordChange(deps Dependencies, requested golem.InputValue[string]) (passwordChange, error) {
	if requested.IsNull() {
		return passwordChange{changed: true, sealed: []byte{}}, nil
	}
	password, provided := requested.Get()
	if !provided {
		return passwordChange{}, nil
	}
	if password == "" {
		return passwordChange{changed: true, sealed: []byte{}}, nil
	}
	sealed, err := deps.Sealer.Seal([]byte(password), []byte(mailSealOwner))
	if err != nil {
		return passwordChange{}, err
	}
	return passwordChange{changed: true, sealed: sealed}, nil
}

// UpdateMailSettings creates or replaces the single mail settings row and returns its
// view. Only an administrator on a read-write browser session may call it. The
// fields are validated first; the password is sealed before storage and kept as is
// when the argument is omitted.
func UpdateMailSettings(ctx context.Context, caller *Caller[Principal], args UpdateMailSettingsArgs) (MailSettingsView, error) {
	if err := requireAdmin(ctx, "updateMailSettings"); err != nil {
		return MailSettingsView{}, err
	}
	if err := requireBrowserSession(ctx, "updateMailSettings"); err != nil {
		return MailSettingsView{}, err
	}
	input, err := validatedMailSettings(args)
	if err != nil {
		return MailSettingsView{}, err
	}
	deps, err := installed()
	if err != nil {
		return MailSettingsView{}, err
	}
	password, err := mailPasswordChange(deps, args.Password)
	if err != nil {
		return MailSettingsView{}, err
	}
	row, err := caller.MailSettingses.Upsert(ctx, MailSettingses.ByID.Value(mailSettingsID),
		MailSettingses.Create(
			MailSettingses.ID.Create(mailSettingsID),
			MailSettingses.Host.Create(input.host),
			MailSettingses.Port.Create(input.port),
			MailSettingses.Username.Create(input.username),
			MailSettingses.SealedPassword.Create(password.sealed),
			MailSettingses.FromAddress.Create(input.from),
			MailSettingses.Security.Create(input.security),
		),
		input.update(password),
		mailSettingsReturned(),
	)
	if err != nil {
		return MailSettingsView{}, err
	}
	return mailSettingsViewOf(row)
}

// update builds the update of an existing settings row, touching the password only
// when it changes.
func (input mailSettingsInput) update(password passwordChange) MailSettingsUpdateInput {
	values := []golem.UpdateValue[MailSettings]{
		MailSettingses.Host.Set(input.host),
		MailSettingses.Port.Set(input.port),
		MailSettingses.Username.Set(input.username),
		MailSettingses.FromAddress.Set(input.from),
		MailSettingses.Security.Set(input.security),
	}
	if password.changed {
		values = append(values, MailSettingses.SealedPassword.Set(password.sealed))
	}
	return MailSettingses.Update(values[0], values[1:]...)
}

// mailTransport is a mailer built from the stored settings, with the host it sends
// through.
type mailTransport struct {
	mailer *notify.Mailer
	host   string
}

// mailTransportFrom builds the mailer from the stored settings, opening the sealed
// password. It returns errMailNotConfigured when no settings exist and errIncompleteRow
// when a column is missing.
func mailTransportFrom(ctx context.Context, settings mailSettingsReader, deps Dependencies) (mailTransport, error) {
	row, found, err := readMailSettings(ctx, settings)
	if err != nil {
		return mailTransport{}, err
	}
	if !found {
		return mailTransport{}, errMailNotConfigured
	}
	host, hostOK := golem.Value(row, MailSettingses.Host).Get()
	port, portOK := golem.Value(row, MailSettingses.Port).Get()
	username, usernameOK := golem.Value(row, MailSettingses.Username).Get()
	sealed, sealedOK := golem.Value(row, MailSettingses.SealedPassword).Get()
	from, fromOK := golem.Value(row, MailSettingses.FromAddress).Get()
	security, securityOK := golem.Value(row, MailSettingses.Security).Get()
	complete := hostOK && portOK && usernameOK && sealedOK && fromOK && securityOK
	if !complete {
		return mailTransport{}, errIncompleteRow
	}
	password, err := openMailPassword(deps, sealed)
	if err != nil {
		return mailTransport{}, err
	}
	mailer := notify.NewMailer(notify.SMTPConfig{
		Host: host, Port: int(port), Username: username, Password: password,
		From: from, Security: notify.Security(security),
	})
	return mailTransport{mailer: mailer, host: host}, nil
}

// openMailPassword unseals the stored password; an empty value means none.
func openMailPassword(deps Dependencies, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	opened, err := deps.Sealer.Open(sealed, []byte(mailSealOwner))
	if err != nil {
		return "", fmt.Errorf("open mail password: %w", err)
	}
	return string(opened), nil
}

// SendTestEmail sends a test message through the stored settings to the calling
// administrator's own email address and returns true. It needs a read-write
// administrator. It refuses with EMAIL_REQUIRED when the administrator has no email,
// MAIL_NOT_CONFIGURED when no settings exist, and MAIL_SEND_FAILED when delivery
// fails.
func SendTestEmail(ctx context.Context, caller *Caller[Principal], _ SendTestEmailArgs) (bool, error) {
	if err := requireWritable(ctx, "sendTestEmail"); err != nil {
		return false, err
	}
	if err := requireAdmin(ctx, "sendTestEmail"); err != nil {
		return false, err
	}
	deps, err := installed()
	if err != nil {
		return false, err
	}
	recipient, err := emailOf(ctx, caller.Users, golem.ActorFrom[Actor](ctx).UserID)
	if errors.Is(err, errMailNoRecipient) {
		return false, refuseNoAdminEmail(nil)
	}
	if err != nil {
		return false, err
	}
	transport, err := mailTransportFrom(ctx, caller.MailSettingses, deps)
	if errors.Is(err, errMailNotConfigured) {
		return false, refuseMailNotConfigured(nil)
	}
	if err != nil {
		return false, err
	}
	message, err := testEmailContent(deps, transport.host).Compose(recipient)
	if err != nil {
		return false, err
	}
	if err = transport.mailer.Send(ctx, message); err != nil {
		return false, refuseMailSendFailed(err)
	}
	return true, nil
}

// emailOf returns the user's email, or errMailNoRecipient when the user has none.
func emailOf(ctx context.Context, users userFinder, userID golem.UUID) (string, error) {
	user, found, err := users.FindFirst(ctx, Users.Where(Users.ID.Eq(userID)), Users.Select(Users.Email))
	if err != nil {
		return "", err
	}
	email, present := golem.Value(user, Users.Email).Get()
	if !found || !present {
		return "", errMailNoRecipient
	}
	return email, nil
}

// inviteSealOwner is the context a sealed invite code is bound to: its invite id.
func inviteSealOwner(inviteID golem.UUID) []byte {
	return []byte(inviteID.String())
}

// enqueueInviteEmail, inside the caller's transaction, seals the raw invite code to the
// invite and enqueues the invite email job. It reports false without doing anything
// when mail is not configured, so the code is never queued in clear text.
func enqueueInviteEmail(ctx context.Context, tx *CallerTx[Principal], deps Dependencies, invite golem.Row[Invite], code string) (bool, error) {
	configured, err := tx.MailSettingses.Count(ctx)
	if err != nil || configured == 0 {
		return false, err
	}
	inviteID, ok := golem.Value(invite, Invites.ID).Get()
	if !ok {
		return false, errIncompleteRow
	}
	sealed, err := deps.Sealer.Seal([]byte(code), inviteSealOwner(inviteID))
	if err != nil {
		return false, err
	}
	pending, err := deps.InviteEmailJob.New(InviteEmailPayload{InviteID: inviteID.String(), SealedCode: sealed})
	if err != nil {
		return false, err
	}
	if _, err = tx.Enqueue(ctx, pending); err != nil {
		return false, err
	}
	return true, nil
}

// RunInviteEmail is the invite email job handler. It sends the invitation unless the
// invite is gone, used, revoked or expired, in which case it succeeds without
// sending. A bad payload, an invite without an address, an undecryptable code or
// unconfigured mail fail terminally, as does a permanent delivery failure; transient
// delivery errors are retried.
func RunInviteEmail(ctx context.Context, system System[Principal], deps Dependencies, job queue.Job[InviteEmailPayload]) error {
	inviteID, err := golem.ParseUUID(job.Payload.InviteID)
	if err != nil {
		return queue.Terminal(fmt.Errorf("invite email payload: %w", err))
	}
	invite, found, err := system.Invites.FindFirst(ctx,
		Invites.Where(Invites.ID.Eq(inviteID)),
		Invites.Select(Invites.Email, Invites.ExpiresAt, Invites.UsedAt, Invites.RevokedAt),
	)
	if err != nil {
		return err
	}
	if !found || !inviteIsOpen(invite, deps.Now()) {
		return nil
	}
	recipient, present := golem.Value(invite, Invites.Email).Get()
	if !present {
		return queue.Terminal(errMailNoRecipient)
	}
	code, err := deps.Sealer.Open(job.Payload.SealedCode, inviteSealOwner(inviteID))
	if err != nil {
		return queue.Terminal(fmt.Errorf("open invite code: %w", err))
	}
	expiresAt, _ := golem.Value(invite, Invites.ExpiresAt).Get()
	message, err := inviteEmailContent(deps, string(code), recipient, expiresAt).Compose(recipient)
	if err != nil {
		return err
	}
	return deliverMail(ctx, system.MailSettingses, deps, message)
}

// inviteIsOpen reports whether the invite is unexpired, unused and unrevoked at now.
func inviteIsOpen(invite golem.Row[Invite], now time.Time) bool {
	expiresAt, _ := golem.Value(invite, Invites.ExpiresAt).Get()
	return expiresAt.After(now) &&
		!golem.Value(invite, Invites.UsedAt).IsPresent() &&
		!golem.Value(invite, Invites.RevokedAt).IsPresent()
}

// inviteEmailContent composes the invitation email: the formatted code, its expiry and
// a link to the sign-up page with the code prefilled when a public address is known.
func inviteEmailContent(deps Dependencies, code, recipient string, expiresAt time.Time) email.Content {
	signUp := publicLink(deps, "Accept invite", signUpPath+"?"+url.Values{inviteQueryName: {code}}.Encode())
	return email.Content{
		Date:     deps.ApplicationNow(),
		Eyebrow:  "Invitation",
		Headline: "You’re invited to nabu.",
		Hero:     &email.Amount{Whole: credential.FormatInviteCode(code)},
		Sentence: []email.Span{{Text: "Use this code with " + recipient + " to create your account. It works once and expires on " + expiresAt.In(deps.Zone).Format(mailDayLayout) + "."}},
		Action:   signUp,
		Reason:   "Someone running a nabu sent you this invite. If you weren’t expecting it, ignore this email.",
	}
}

// testEmailContent composes the message sent by SendTestEmail, naming the host used.
func testEmailContent(deps Dependencies, host string) email.Content {
	return email.Content{
		Date:     deps.ApplicationNow(),
		Eyebrow:  "Mail server",
		Headline: "Mail is working.",
		Sentence: []email.Span{{Text: "nabu sent this through "}, {Text: host, Strong: true}, {Text: ". Alerts and invites will arrive the same way."}},
		Reason:   "Sent because someone pressed “Send test email” in Settings.",
	}
}

// deliverMail sends the message through the stored settings. Unconfigured mail and
// permanent delivery failures are terminal for the job queue; other failures are
// retried.
func deliverMail(ctx context.Context, settings mailSettingsReader, deps Dependencies, message notify.Message) error {
	transport, err := mailTransportFrom(ctx, settings, deps)
	if errors.Is(err, errMailNotConfigured) {
		return queue.Terminal(err)
	}
	if err != nil {
		return err
	}
	return classifyMailFailure(transport.mailer.Send(ctx, message))
}

// classifyMailFailure marks permanent mail errors terminal for the job queue and
// returns any other error unchanged.
func classifyMailFailure(err error) error {
	var failure *notify.MailError
	if errors.As(err, &failure) && failure.Permanent() {
		return queue.Terminal(err)
	}
	return err
}
