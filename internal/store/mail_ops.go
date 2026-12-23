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

type mailSettingsReader interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[MailSettings]) (golem.Row[MailSettings], bool, error)
}

func mailSettingsReturned() golem.Projection[MailSettings] {
	return MailSettingses.Select(
		MailSettingses.ID, MailSettingses.Host, MailSettingses.Port, MailSettingses.Username,
		MailSettingses.SealedPassword, MailSettingses.FromAddress, MailSettingses.Security, MailSettingses.UpdatedAt,
	)
}

func readMailSettings(ctx context.Context, settings mailSettingsReader) (golem.Row[MailSettings], bool, error) {
	return settings.FindFirst(ctx, MailSettingses.Where(golem.All[MailSettings]()), mailSettingsReturned())
}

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

type mailSettingsInput struct {
	host     string
	port     int32
	username string
	from     string
	security MailSecurity
}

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

type passwordChange struct {
	changed bool
	sealed  []byte
}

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

type mailTransport struct {
	mailer *notify.Mailer
	host   string
}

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

func inviteSealOwner(inviteID golem.UUID) []byte {
	return []byte(inviteID.String())
}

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

func inviteIsOpen(invite golem.Row[Invite], now time.Time) bool {
	expiresAt, _ := golem.Value(invite, Invites.ExpiresAt).Get()
	return expiresAt.After(now) &&
		!golem.Value(invite, Invites.UsedAt).IsPresent() &&
		!golem.Value(invite, Invites.RevokedAt).IsPresent()
}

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

func testEmailContent(deps Dependencies, host string) email.Content {
	return email.Content{
		Date:     deps.ApplicationNow(),
		Eyebrow:  "Mail server",
		Headline: "Mail is working.",
		Sentence: []email.Span{{Text: "nabu sent this through "}, {Text: host, Strong: true}, {Text: ". Alerts and invites will arrive the same way."}},
		Reason:   "Sent because someone pressed “Send test email” in Settings.",
	}
}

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

func classifyMailFailure(err error) error {
	var failure *notify.MailError
	if errors.As(err, &failure) && failure.Permanent() {
		return queue.Terminal(err)
	}
	return err
}
