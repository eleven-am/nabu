package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"time"

	mail "github.com/wneessen/go-mail"
)

const (
	smtpTimeout          = 30 * time.Second
	firstPermanentStatus = 500
)

type Security string

const (
	SecurityStartTLS Security = "starttls"
	SecurityTLS      Security = "tls"
	SecurityNone     Security = "none"
)

type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	Security Security
}

type InlineImage struct {
	ContentID string
	MIMEType  string
	Data      []byte
}

type Message struct {
	To      string
	Subject string
	Body    string
	HTML    string
	Images  []InlineImage
}

type Mailer struct {
	config SMTPConfig
}

func NewMailer(config SMTPConfig) *Mailer {
	return &Mailer{config: config}
}

func (m *Mailer) Send(ctx context.Context, message Message) error {
	envelope, err := m.envelope(message)
	if err != nil {
		return &MailError{permanent: true, Cause: err}
	}
	client, err := m.client()
	if err != nil {
		return &MailError{permanent: true, Cause: err}
	}
	if err = client.DialAndSendWithContext(ctx, envelope); err != nil {
		return &MailError{permanent: permanentSMTPFailure(err), Cause: err}
	}
	return nil
}

func (m *Mailer) envelope(message Message) (*mail.Msg, error) {
	envelope := mail.NewMsg()
	if err := envelope.From(m.config.From); err != nil {
		return nil, fmt.Errorf("sender address: %w", err)
	}
	if err := envelope.To(message.To); err != nil {
		return nil, fmt.Errorf("recipient address: %w", err)
	}
	envelope.Subject(message.Subject)
	envelope.SetBodyString(mail.TypeTextPlain, message.Body)
	if message.HTML != "" {
		envelope.AddAlternativeString(mail.TypeTextHTML, message.HTML)
	}
	for _, image := range message.Images {
		if err := envelope.EmbedReader(image.ContentID, bytes.NewReader(image.Data),
			mail.WithFileContentID(image.ContentID), mail.WithFileContentType(mail.ContentType(image.MIMEType))); err != nil {
			return nil, fmt.Errorf("inline image %s: %w", image.ContentID, err)
		}
	}
	return envelope, nil
}

func (m *Mailer) client() (*mail.Client, error) {
	options := []mail.Option{mail.WithPort(m.config.Port), mail.WithTimeout(smtpTimeout)}
	connection, err := m.config.Security.connection()
	if err != nil {
		return nil, err
	}
	options = append(options, connection.options...)
	if m.config.Username != "" {
		options = append(options,
			mail.WithSMTPAuth(connection.auth),
			mail.WithUsername(m.config.Username),
			mail.WithPassword(m.config.Password),
		)
	}
	return mail.NewClient(m.config.Host, options...)
}

type connectionProfile struct {
	options []mail.Option
	auth    mail.SMTPAuthType
}

func (s Security) connection() (connectionProfile, error) {
	switch s {
	case SecurityStartTLS:
		return connectionProfile{options: []mail.Option{mail.WithTLSPolicy(mail.TLSMandatory)}, auth: mail.SMTPAuthAutoDiscover}, nil
	case SecurityTLS:
		return connectionProfile{options: []mail.Option{mail.WithSSL()}, auth: mail.SMTPAuthAutoDiscover}, nil
	case SecurityNone:
		return connectionProfile{options: []mail.Option{mail.WithTLSPolicy(mail.NoTLS)}, auth: mail.SMTPAuthPlainNoEnc}, nil
	default:
		return connectionProfile{}, fmt.Errorf("unknown smtp security %q", string(s))
	}
}

func permanentSMTPFailure(err error) bool {
	var sendFailure *mail.SendError
	if errors.As(err, &sendFailure) {
		return !sendFailure.IsTemp()
	}
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return reply.Code >= firstPermanentStatus
	}
	return false
}

type MailError struct {
	permanent bool
	Cause     error
}

func (e *MailError) Permanent() bool {
	return e.permanent
}

func (e *MailError) Error() string {
	return fmt.Sprintf("send mail: %v", e.Cause)
}

func (e *MailError) Unwrap() error {
	return e.Cause
}
