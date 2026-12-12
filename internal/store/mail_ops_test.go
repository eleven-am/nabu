package store_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	mailPassword  = "s3cret-smtp-pass"
	mailWaitLimit = 5 * time.Second
	mailQuietSpan = 400 * time.Millisecond
)

func mailAdmin(t *testing.T, env *storetest.Env) storetest.TestUser {
	t.Helper()
	return env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")
}

func mailSettingsFor(server *smtpfake.Server) store.UpdateMailSettingsArgs {
	return store.UpdateMailSettingsArgs{
		Host:        server.Host(),
		Port:        int32(server.Port()),
		FromAddress: storetest.MailFromAddress,
		Security:    store.MailSecurityNone,
	}
}

func updateMail(t *testing.T, env *storetest.Env, admin storetest.TestUser, args store.UpdateMailSettingsArgs) (store.MailSettingsView, error) {
	t.Helper()
	return store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.UpdateMailSettings, args)
}

func awaitMessages(t *testing.T, server *smtpfake.Server, want int) []smtpfake.Message {
	t.Helper()
	deadline := time.Now().Add(mailWaitLimit)
	for time.Now().Before(deadline) {
		if messages := server.Messages(); len(messages) >= want {
			return messages
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("delivered %d messages, want %d", len(server.Messages()), want)
	return nil
}

func awaitAttempts(t *testing.T, server *smtpfake.Server, want int) {
	t.Helper()
	deadline := time.Now().Add(mailWaitLimit)
	for time.Now().Before(deadline) {
		if server.Attempts() >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server saw %d delivery attempts, want %d", server.Attempts(), want)
}

func TestMailSettingsAreAdminOnly(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	member := env.AddUser(t, "member", store.RoleMember)
	server := smtpfake.New(t)
	if _, err := updateMail(t, env, admin, mailSettingsFor(server)); err != nil {
		t.Fatalf("admin update: %v", err)
	}

	if _, err := updateMail(t, env, member, mailSettingsFor(server)); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("member update error = %v, want FORBIDDEN", err)
	}
	if _, err := store.Query(ctx, env.Caller(t, member, store.ScopeReadWrite), store.ViewMailSettings, store.MailSettingsArgs{}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("member view error = %v, want FORBIDDEN", err)
	}
	if _, err := store.Mutate(ctx, env.Caller(t, admin, store.ScopeRead), store.UpdateMailSettings, mailSettingsFor(server)); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("read scope update error = %v, want FORBIDDEN", err)
	}
	if _, err := store.Mutate(ctx, env.Caller(t, member, store.ScopeReadWrite), store.SendTestEmail, store.SendTestEmailArgs{}); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("member test email error = %v, want FORBIDDEN", err)
	}
}

func TestViewMailSettingsIsEmptyUntilConfiguredAndNeverShowsThePassword(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	caller := env.Caller(t, admin, store.ScopeRead)

	view, err := store.Query(ctx, caller, store.ViewMailSettings, store.MailSettingsArgs{})
	if err != nil || view != nil {
		t.Fatalf("unconfigured view = %v, error %v; want nil", view, err)
	}
	args := mailSettingsFor(smtpfake.New(t))
	args.Password = golem.InputValueOf(mailPassword)
	args.Username = "mailer"
	if _, err = updateMail(t, env, admin, args); err != nil {
		t.Fatalf("update: %v", err)
	}

	view, err = store.Query(ctx, caller, store.ViewMailSettings, store.MailSettingsArgs{})
	if err != nil || view == nil {
		t.Fatalf("configured view = %v, error %v", view, err)
	}
	if !view.PasswordSet || view.Username != "mailer" || view.Host != args.Host || view.Port != args.Port || view.FromAddress != storetest.MailFromAddress || view.Security != store.MailSecurityNone {
		t.Fatalf("view = %+v", view)
	}
}

func TestMailPasswordIsSealedAtRest(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	args := mailSettingsFor(smtpfake.New(t))
	args.Password = golem.InputValueOf(mailPassword)

	if _, err := updateMail(t, env, admin, args); err != nil {
		t.Fatal(err)
	}

	row, found, err := env.System.MailSettingses.FindFirst(context.Background(), store.MailSettingses.Where(golem.All[store.MailSettings]()), store.MailSettingses.Select(store.MailSettingses.SealedPassword))
	if err != nil || !found {
		t.Fatalf("mail settings row: found=%v err=%v", found, err)
	}
	sealed, _ := golem.Value(row, store.MailSettingses.SealedPassword).Get()
	if len(sealed) == 0 || strings.Contains(string(sealed), mailPassword) {
		t.Fatalf("stored password = %q, want an opaque sealed value", sealed)
	}
}

func TestUpdateMailSettingsKeepsClearsAndReplacesThePassword(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t, smtpfake.RequireAuth(smtpfake.Credentials{Username: "mailer", Password: mailPassword}))
	args := mailSettingsFor(server)
	args.Username = "mailer"
	args.Password = golem.InputValueOf(mailPassword)
	if _, err := updateMail(t, env, admin, args); err != nil {
		t.Fatal(err)
	}
	sendTest := func() error {
		_, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.SendTestEmail, store.SendTestEmailArgs{})
		return err
	}

	args.Password = golem.InputValue[string]{}
	args.Port = int32(server.Port())
	view, err := updateMail(t, env, admin, args)
	if err != nil || !view.PasswordSet {
		t.Fatalf("update without a password: view %+v, error %v", view, err)
	}
	if err = sendTest(); err != nil {
		t.Fatalf("the kept password no longer authenticates: %v", err)
	}

	args.Password = golem.InputValueOf("a different password")
	if _, err = updateMail(t, env, admin, args); err != nil {
		t.Fatal(err)
	}
	identityRefusedWith(t, sendTest(), "MAIL_SEND_FAILED")

	args.Password = golem.InputValueOf(mailPassword)
	if _, err = updateMail(t, env, admin, args); err != nil {
		t.Fatal(err)
	}
	if err = sendTest(); err != nil {
		t.Fatalf("the replaced password does not authenticate: %v", err)
	}

	args.Password = golem.NullInputValue[string]()
	view, err = updateMail(t, env, admin, args)
	if err != nil || view.PasswordSet {
		t.Fatalf("clearing the password: view %+v, error %v", view, err)
	}
}

func TestUpdateMailSettingsRefusesInvalidValues(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	valid := mailSettingsFor(smtpfake.New(t))
	tests := map[string]struct {
		change func(*store.UpdateMailSettingsArgs)
		reason golem.Reason
	}{
		"blank host":       {func(a *store.UpdateMailSettingsArgs) { a.Host = "  " }, "INVALID_MAIL_HOST"},
		"port zero":        {func(a *store.UpdateMailSettingsArgs) { a.Port = 0 }, "INVALID_MAIL_PORT"},
		"port too large":   {func(a *store.UpdateMailSettingsArgs) { a.Port = 65536 }, "INVALID_MAIL_PORT"},
		"bad from address": {func(a *store.UpdateMailSettingsArgs) { a.FromAddress = "nope" }, "INVALID_FROM_ADDRESS"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			args := valid
			test.change(&args)

			_, err := updateMail(t, env, admin, args)

			identityRefusedWith(t, err, test.reason)
		})
	}
	count, err := env.System.MailSettingses.Count(context.Background())
	if err != nil || count != 0 {
		t.Fatalf("settings rows = %d, error %v; want none after refusals", count, err)
	}
}

func TestSendTestEmailDeliversToTheAdministrator(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t)
	env.ConfigureMail(t, admin, server)

	sent, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.SendTestEmail, store.SendTestEmailArgs{})

	if err != nil || !sent {
		t.Fatalf("send test email = %v, error %v", sent, err)
	}
	messages := server.Messages()
	if len(messages) != 1 || messages[0].To[0] != "owner@example.test" || messages[0].From != storetest.MailFromAddress {
		t.Fatalf("messages = %+v", messages)
	}
	want := "MAIL SERVER\nMail is working.\n\nnabu sent this through " + server.Host() + ". Alerts and invites will arrive the same way.\n\nSent because someone pressed “Send test email” in Settings.\n"
	if messages[0].Subject != "Mail is working." || plainBody(messages[0]) != want {
		t.Fatalf("message = %+v\nwant body %q", messages[0], want)
	}
	if !strings.Contains(messages[0].HTML, "Mail is working.") || strings.Contains(messages[0].HTML, "<a ") {
		t.Fatalf("html = %s", messages[0].HTML)
	}
}

func TestSendTestEmailRefusals(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	withoutEmail := env.AddUser(t, "guest", store.RoleAdmin)
	_, err := store.Mutate(ctx, env.Caller(t, withoutEmail, store.ScopeReadWrite), store.SendTestEmail, store.SendTestEmailArgs{})
	identityRefusedWith(t, err, "EMAIL_REQUIRED")

	admin := env.AddUserWithEmail(t, "owner", store.RoleAdmin, "owner@example.test")
	caller := env.Caller(t, admin, store.ScopeReadWrite)
	send := func() error {
		_, err := store.Mutate(ctx, caller, store.SendTestEmail, store.SendTestEmailArgs{})
		return err
	}

	identityRefusedWith(t, send(), "MAIL_NOT_CONFIGURED")
	server := smtpfake.New(t, smtpfake.RejectRecipients(550, "mailbox unavailable"))
	env.ConfigureMail(t, admin, server)
	err = send()
	identityRefusedWith(t, err, "MAIL_SEND_FAILED")
	if strings.Contains(err.Error(), server.Host()) || strings.Contains(err.Error(), "mailbox unavailable") {
		t.Fatalf("the refusal leaks transport detail: %v", err)
	}
}

func TestInviteIsEmailedWithTheSignUpLinkWhenMailIsConfigured(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t)
	env.ConfigureMail(t, admin, server)
	env.StartWorker(t)

	created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: "Guest@Example.test"})
	if err != nil {
		t.Fatal(err)
	}

	message := awaitMessages(t, server, 1)[0]
	if len(message.To) != 1 || message.To[0] != "guest@example.test" {
		t.Fatalf("recipients = %v", message.To)
	}
	link := "https://nabu.test/signup?invite=" + url.QueryEscape(created.Code)
	expiresAt, _ := golem.Value(created.Invite, store.Invites.ExpiresAt).Get()
	inviteExpiry := expiresAt.UTC().Format("2 January")
	display := created.Code[:3] + "-" + created.Code[3:]
	want := "INVITATION\nYou’re invited to nabu.\n\n" + display + "\n\nUse this code with guest@example.test to create your account. It works once and expires on " + inviteExpiry + ".\n\n" +
		"Accept invite: " + link + "\n\nSomeone running a nabu sent you this invite. If you weren’t expecting it, ignore this email.\n"
	if message.Subject != "You’re invited to nabu." || plainBody(message) != want {
		t.Fatalf("message = %+v\nwant body %q", message, want)
	}
	if !strings.Contains(message.HTML, display) || !strings.Contains(message.HTML, "Accept invite") || strings.Contains(message.HTML, "paste") {
		t.Fatalf("html lacks the code or the link, or still offers to paste it: %s", message.HTML)
	}
}

func TestInviteCodeIsNotWrittenToTheDatabaseInTheClear(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	env.ConfigureMail(t, admin, smtpfake.New(t))

	created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})
	if err != nil {
		t.Fatal(err)
	}

	stored := databaseBytes(t, env)
	if !strings.Contains(stored, identityInviteeEmail) {
		t.Fatalf("control failed: the invitee %q is not in the database files", identityInviteeEmail)
	}
	if strings.Contains(stored, created.Code) {
		t.Fatal("the raw invite code is readable in the database files")
	}
}

func databaseBytes(t *testing.T, env *storetest.Env) string {
	t.Helper()
	var contents strings.Builder
	for _, path := range []string{env.DatabasePath, env.DatabasePath + "-wal"} {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		contents.Write(data)
	}
	return contents.String()
}

func TestCreatingAnInviteWithoutMailSettingsStillSucceeds(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	env.StartWorker(t)

	created, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})

	if err != nil || created.Code == "" {
		t.Fatalf("create invite = %+v, error %v", created, err)
	}
}

func TestRevokedInviteIsNotEmailed(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t)
	env.ConfigureMail(t, admin, server)
	caller := env.Caller(t, admin, store.ScopeReadWrite)
	created, err := store.Mutate(ctx, caller, store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail})
	if err != nil {
		t.Fatal(err)
	}
	inviteID, _ := golem.Value(created.Invite, store.Invites.ID).Get()
	if _, err = store.Mutate(ctx, caller, store.RevokeInvite, store.RevokeInviteArgs{ID: inviteID}); err != nil {
		t.Fatal(err)
	}

	env.StartWorker(t)
	time.Sleep(mailQuietSpan)

	if attempts := server.Attempts(); attempts != 0 {
		t.Fatalf("a revoked invite was emailed (%d attempts)", attempts)
	}
}

func TestInviteEmailPermanentFailureIsNotRetried(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t, smtpfake.RejectRecipients(550, "no such mailbox"))
	env.ConfigureMail(t, admin, server)
	env.StartWorker(t)

	if _, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail}); err != nil {
		t.Fatal(err)
	}

	awaitAttempts(t, server, 1)
	time.Sleep(mailQuietSpan)
	if attempts := server.Attempts(); attempts != 1 {
		t.Fatalf("permanent failure was attempted %d times, want 1", attempts)
	}
}

func TestInviteEmailTemporaryFailureIsRetriedUntilTheJobGivesUp(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	server := smtpfake.New(t, smtpfake.RejectRecipients(451, "try again later"))
	env.ConfigureMail(t, admin, server)
	env.StartWorker(t)

	if _, err := store.Mutate(context.Background(), env.Caller(t, admin, store.ScopeReadWrite), store.CreateInvite, store.CreateInviteArgs{Email: identityInviteeEmail}); err != nil {
		t.Fatal(err)
	}

	awaitAttempts(t, server, 3)
	time.Sleep(mailQuietSpan)
	if attempts := server.Attempts(); attempts != 3 {
		t.Fatalf("temporary failure was attempted %d times, want the job's 3", attempts)
	}
}
