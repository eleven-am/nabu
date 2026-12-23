package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// MailSecurity is how nabu secures its connection to the mail server.
type MailSecurity string

const (
	// MailSecurityStartTLS starts in plain text and upgrades the connection with STARTTLS.
	MailSecurityStartTLS MailSecurity = "starttls"
	// MailSecurityTLS wraps the whole connection in TLS from the start.
	MailSecurityTLS MailSecurity = "tls"
	// MailSecurityNone sends over an unencrypted connection.
	MailSecurityNone MailSecurity = "none"
)

// GolemEnum declares the GraphQL values of MailSecurity.
func (MailSecurity) GolemEnum() golem.EnumSpec[MailSecurity] {
	return golem.DefineEnum(
		golem.EnumValue(MailSecurityStartTLS, golem.GraphQLValue("starttls")),
		golem.EnumValue(MailSecurityTLS, golem.GraphQLValue("tls")),
		golem.EnumValue(MailSecurityNone, golem.GraphQLValue("none")),
	)
}

// ReminderKind is the sort of reminder email nabu sends a user.
type ReminderKind string

const (
	// ReminderConsentEnding warns that a bank consent is about to end; its subject is the bank session.
	ReminderConsentEnding ReminderKind = "consent_ending"
	// ReminderChargeUpcoming announces recurring charges that are about to be taken.
	ReminderChargeUpcoming ReminderKind = "charge_upcoming"
	// ReminderPriceIncrease reports that a recurring charge now costs more.
	ReminderPriceIncrease ReminderKind = "price_increase"
)

// GolemEnum declares the GraphQL values of ReminderKind.
func (ReminderKind) GolemEnum() golem.EnumSpec[ReminderKind] {
	return golem.DefineEnum(
		golem.EnumValue(ReminderConsentEnding, golem.GraphQLValue("consent_ending")),
		golem.EnumValue(ReminderChargeUpcoming, golem.GraphQLValue("charge_upcoming")),
		golem.EnumValue(ReminderPriceIncrease, golem.GraphQLValue("price_increase")),
	)
}

// MailSettings is the installation's outgoing mail server, used for invites and reminders. It is a single row with ID 1, edited by an admin.
type MailSettings struct {
	_ struct{} `golem:"model;id=nabu.MailSettings;table=mail_settings"`

	// ID is always 1: the table holds one row.
	ID int32 `db:"id" golem:"id=nabu.MailSettings.ID;pk"`
	// Host is the mail server's hostname.
	Host string `db:"host" golem:"type=varchar(255)"`
	// Port is the mail server's port.
	Port int32 `db:"port"`
	// Username is the account used to authenticate to the mail server.
	Username string `db:"username" golem:"type=varchar(255)"`
	// SealedPassword is the account's password, encrypted with the server's secret key. It is never readable through the API.
	SealedPassword []byte `db:"sealed_password" golem:"internal"`
	// FromAddress is the address nabu sends from.
	FromAddress string `db:"from_address" golem:"type=varchar(254)"`
	// Security is how the connection to the server is secured.
	Security MailSecurity `db:"security"`
	// UpdatedAt is when the settings were last changed.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel exposes no GraphQL operations for MailSettings.
func (MailSettings) GolemModel() golem.ModelSpec[MailSettings] {
	return golem.DefineModel(
		golem.GraphQL[MailSettings](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets admins read the row. A read-write admin credential may create or change it through UpdateMailSettings.
func (MailSettings) DefinePolicy(rules *golem.Rules[MailSettings], actor Actor) {
	if !actor.Authenticated || actor.Role != RoleAdmin {
		return
	}
	rules.CanRead(golem.All[MailSettings]())
	if writable(actor) {
		golem.Within(rules, UpdateMailSettings).CanCreate(golem.All[MailSettings]())
		golem.Within(rules, UpdateMailSettings).CanUpdate(golem.All[MailSettings]())
	}
}

// ReminderLog records that a reminder was claimed for sending, so the same reminder is never sent twice. There is at most one row per user, kind and subject. A worker claims a reminder by creating the row, and marks it delivered once the email is accepted; a claim that is never delivered goes stale and can be claimed again.
type ReminderLog struct {
	_ struct{} `golem:"model;id=nabu.ReminderLog;table=reminder_logs"`
	_ struct{} `golem:"unique=uq_reminder_logs_user_kind_subject(user_id,kind,subject_key)"`

	// ID identifies the log row.
	ID golem.UUID `db:"id" golem:"id=nabu.ReminderLog.ID;pk;default=uuid"`
	// UserID is the user the reminder is for.
	UserID golem.UUID `db:"user_id" golem:"immutable"`
	// Kind is the sort of reminder.
	Kind ReminderKind `db:"kind" golem:"immutable"`
	// SubjectKey identifies what the reminder is about, for example a bank session or a set of recurring series, so each subject is reminded once.
	SubjectKey string `db:"subject_key" golem:"immutable;type=varchar(255)"`
	// ClaimedAt is when a worker last claimed the reminder for sending.
	ClaimedAt time.Time `db:"claimed_at" golem:"default=now"`
	// DeliveredAt is when the email was accepted for delivery; null while the claim is unfinished.
	DeliveredAt golem.Null[time.Time] `db:"delivered_at"`
}

// GolemModel exposes no GraphQL operations for ReminderLog.
func (ReminderLog) GolemModel() golem.ModelSpec[ReminderLog] {
	return golem.DefineModel(
		golem.GraphQL[ReminderLog](golem.GraphQLOperations()),
	)
}

// DefinePolicy grants no access: rows are reached only through the server's own reminder operations.
func (ReminderLog) DefinePolicy(*golem.Rules[ReminderLog], Actor) {}
