package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type MailSecurity string

const (
	MailSecurityStartTLS MailSecurity = "starttls"
	MailSecurityTLS      MailSecurity = "tls"
	MailSecurityNone     MailSecurity = "none"
)

func (MailSecurity) GolemEnum() golem.EnumSpec[MailSecurity] {
	return golem.DefineEnum(
		golem.EnumValue(MailSecurityStartTLS, golem.GraphQLValue("starttls")),
		golem.EnumValue(MailSecurityTLS, golem.GraphQLValue("tls")),
		golem.EnumValue(MailSecurityNone, golem.GraphQLValue("none")),
	)
}

type ReminderKind string

const (
	ReminderConsentEnding  ReminderKind = "consent_ending"
	ReminderChargeUpcoming ReminderKind = "charge_upcoming"
	ReminderPriceIncrease  ReminderKind = "price_increase"
)

func (ReminderKind) GolemEnum() golem.EnumSpec[ReminderKind] {
	return golem.DefineEnum(
		golem.EnumValue(ReminderConsentEnding, golem.GraphQLValue("consent_ending")),
		golem.EnumValue(ReminderChargeUpcoming, golem.GraphQLValue("charge_upcoming")),
		golem.EnumValue(ReminderPriceIncrease, golem.GraphQLValue("price_increase")),
	)
}

type MailSettings struct {
	_ struct{} `golem:"model;id=nabu.MailSettings;table=mail_settings"`

	ID             int32        `db:"id" golem:"id=nabu.MailSettings.ID;pk"`
	Host           string       `db:"host" golem:"type=varchar(255)"`
	Port           int32        `db:"port"`
	Username       string       `db:"username" golem:"type=varchar(255)"`
	SealedPassword []byte       `db:"sealed_password" golem:"internal"`
	FromAddress    string       `db:"from_address" golem:"type=varchar(254)"`
	Security       MailSecurity `db:"security"`
	UpdatedAt      time.Time    `db:"updated_at" golem:"updated;readonly"`
}

func (MailSettings) GolemModel() golem.ModelSpec[MailSettings] {
	return golem.DefineModel(
		golem.GraphQL[MailSettings](golem.GraphQLOperations()),
	)
}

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

type ReminderLog struct {
	_ struct{} `golem:"model;id=nabu.ReminderLog;table=reminder_logs"`
	_ struct{} `golem:"unique=uq_reminder_logs_user_kind_subject(user_id,kind,subject_key)"`

	ID          golem.UUID            `db:"id" golem:"id=nabu.ReminderLog.ID;pk;default=uuid"`
	UserID      golem.UUID            `db:"user_id" golem:"immutable"`
	Kind        ReminderKind          `db:"kind" golem:"immutable"`
	SubjectKey  string                `db:"subject_key" golem:"immutable;type=varchar(255)"`
	ClaimedAt   time.Time             `db:"claimed_at" golem:"default=now"`
	DeliveredAt golem.Null[time.Time] `db:"delivered_at"`
}

func (ReminderLog) GolemModel() golem.ModelSpec[ReminderLog] {
	return golem.DefineModel(
		golem.GraphQL[ReminderLog](golem.GraphQLOperations()),
	)
}

func (ReminderLog) DefinePolicy(*golem.Rules[ReminderLog], Actor) {}
