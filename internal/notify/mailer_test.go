package notify_test

import (
	"bytes"
	"context"
	"errors"
	"net"
	"slices"
	"strconv"
	"testing"

	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/notify/smtpfake"
)

func plainConfig(server *smtpfake.Server) notify.SMTPConfig {
	return notify.SMTPConfig{Host: server.Host(), Port: server.Port(), From: "nabu@example.test", Security: notify.SecurityNone}
}

func welcome() notify.Message {
	return notify.Message{To: "ana@example.test", Subject: "Welcome to nabu", Body: "Sign up: https://nabu.test/signup?invite=abc=def"}
}

func requireMailError(t *testing.T, err error) *notify.MailError {
	t.Helper()
	var failure *notify.MailError
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want *notify.MailError", err)
	}
	return failure
}

func TestMailerDeliversSubjectAndBodyIntact(t *testing.T) {
	server := smtpfake.New(t)

	if err := notify.NewMailer(plainConfig(server)).Send(context.Background(), welcome()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	messages := server.Messages()
	if len(messages) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(messages))
	}
	got := messages[0]
	if got.From != "nabu@example.test" || len(got.To) != 1 || got.To[0] != "ana@example.test" {
		t.Errorf("envelope = %q -> %v", got.From, got.To)
	}
	if got.Subject != "Welcome to nabu" {
		t.Errorf("subject = %q", got.Subject)
	}
	if got.Body != welcome().Body {
		t.Errorf("body = %q, want %q", got.Body, welcome().Body)
	}
}

func TestMailerAuthenticatesWithTheConfiguredCredentials(t *testing.T) {
	server := smtpfake.New(t, smtpfake.RequireAuth(smtpfake.Credentials{Username: "mailer", Password: "s3cret"}))
	config := plainConfig(server)
	config.Username, config.Password = "mailer", "s3cret"

	if err := notify.NewMailer(config).Send(context.Background(), welcome()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(server.Messages()) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(server.Messages()))
	}
}

func TestMailerRefusedCredentialsAreAPermanentFailure(t *testing.T) {
	server := smtpfake.New(t, smtpfake.RequireAuth(smtpfake.Credentials{Username: "mailer", Password: "s3cret"}))
	config := plainConfig(server)
	config.Username, config.Password = "mailer", "wrong"

	err := notify.NewMailer(config).Send(context.Background(), welcome())

	if failure := requireMailError(t, err); !failure.Permanent() {
		t.Fatalf("rejected credentials are retryable: %v", err)
	}
	if len(server.Messages()) != 0 {
		t.Fatal("a message was delivered despite the failed login")
	}
}

func TestMailerClassifiesRecipientRejections(t *testing.T) {
	tests := map[string]struct {
		code      int
		permanent bool
	}{
		"mailbox unavailable is permanent":      {code: 550, permanent: true},
		"greylisting is retryable":              {code: 451, permanent: false},
		"mailbox temporarily full is retryable": {code: 452, permanent: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			server := smtpfake.New(t, smtpfake.RejectRecipients(test.code, "no"))

			err := notify.NewMailer(plainConfig(server)).Send(context.Background(), welcome())

			if failure := requireMailError(t, err); failure.Permanent() != test.permanent {
				t.Fatalf("Permanent() = %v, want %v (%v)", failure.Permanent(), test.permanent, err)
			}
		})
	}
}

func TestMailerUnreachableServerIsRetryable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	number, _ := strconv.Atoi(port)

	err = notify.NewMailer(notify.SMTPConfig{Host: "127.0.0.1", Port: number, From: "nabu@example.test", Security: notify.SecurityNone}).
		Send(context.Background(), welcome())

	if failure := requireMailError(t, err); failure.Permanent() {
		t.Fatalf("a refused connection is permanent: %v", err)
	}
}

func TestMailerStartTLSRefusesAServerWithoutTLS(t *testing.T) {
	server := smtpfake.New(t)
	config := plainConfig(server)
	config.Security = notify.SecurityStartTLS

	err := notify.NewMailer(config).Send(context.Background(), welcome())

	_ = requireMailError(t, err)
	if len(server.Messages()) != 0 {
		t.Fatal("a message was sent in plaintext although STARTTLS is required")
	}
}

func TestMailerInvalidRecipientAndSecurityArePermanent(t *testing.T) {
	server := smtpfake.New(t)
	badRecipient := welcome()
	badRecipient.To = "not an address"
	unknownSecurity := plainConfig(server)
	unknownSecurity.Security = "carrier-pigeon"

	tests := map[string]struct {
		config  notify.SMTPConfig
		message notify.Message
	}{
		"invalid recipient": {config: plainConfig(server), message: badRecipient},
		"unknown security":  {config: unknownSecurity, message: welcome()},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := notify.NewMailer(test.config).Send(context.Background(), test.message)

			if failure := requireMailError(t, err); !failure.Permanent() {
				t.Fatalf("Permanent() = false: %v", err)
			}
		})
	}
	if server.Attempts() != 0 {
		t.Fatal("the server was contacted for an unsendable message")
	}
}

func TestMailerSendsATextAndHTMLAlternativeWithInlineImages(t *testing.T) {
	server := smtpfake.New(t)
	message := welcome()
	message.HTML = "<p>Welcome <img src=\"cid:mark\"></p>"
	message.Images = []notify.InlineImage{{ContentID: "mark", MIMEType: "image/png", Data: []byte{0x89, 'P', 'N', 'G', 1, 2, 3}}}

	if err := notify.NewMailer(plainConfig(server)).Send(context.Background(), message); err != nil {
		t.Fatalf("Send: %v", err)
	}

	got := server.Messages()[0]
	if got.Body != message.Body || got.HTML != message.HTML {
		t.Errorf("text = %q, html = %q", got.Body, got.HTML)
	}
	if len(got.Images) != 1 || got.Images[0].ContentID != "mark" || got.Images[0].ContentType != "image/png" || !bytes.Equal(got.Images[0].Data, message.Images[0].Data) {
		t.Errorf("images = %+v", got.Images)
	}
	want := []string{"multipart/related", "multipart/alternative", "text/plain", "text/html", "image/png"}
	if !slices.Equal(got.ContentTypes, want) {
		t.Errorf("structure = %v, want %v", got.ContentTypes, want)
	}
}

func TestMailerKeepsATextOnlyMessageSinglePart(t *testing.T) {
	server := smtpfake.New(t)

	if err := notify.NewMailer(plainConfig(server)).Send(context.Background(), welcome()); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if got := server.Messages()[0]; !slices.Equal(got.ContentTypes, []string{"text/plain"}) || got.HTML != "" || len(got.Images) != 0 {
		t.Errorf("message = %+v, want one text part", got)
	}
}
