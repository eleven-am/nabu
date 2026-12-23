// Package notify delivers messages from nabu to people outside the app: push
// notices through Pushover and email through an SMTP server.
//
// Pushover sends a title and message to one Pushover account. Mailer sends a Message,
// with an optional HTML part and inline images, through a configured SMTP server. Both
// report failures in a form that says whether retrying can help: see
// DeliveryError.Permanent and MailError.Permanent. The email subpackage builds the
// content of nabu's emails; smtpfake is an SMTP server for tests.
package notify
