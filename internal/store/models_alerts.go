package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type AlertKind string

const (
	AlertPriceIncrease AlertKind = "price_increase"
	AlertInviteLocked  AlertKind = "invite_locked"
)

func (AlertKind) GolemEnum() golem.EnumSpec[AlertKind] {
	return golem.DefineEnum(
		golem.EnumValue(AlertPriceIncrease, golem.GraphQLValue("price_increase")),
		golem.EnumValue(AlertInviteLocked, golem.GraphQLValue("invite_locked")),
	)
}

type Alert struct {
	_ struct{} `golem:"model;id=nabu.Alert;table=alerts;graphql=Alert"`
	_ struct{} `golem:"unique=uq_alerts_user_series_changed_on(user_id,series_id,changed_on)"`

	ID          golem.UUID                `db:"id" golem:"id=nabu.Alert.ID;pk;default=uuid"`
	UserID      golem.UUID                `db:"user_id" golem:"internal;immutable"`
	Kind        AlertKind                 `db:"kind" golem:"immutable"`
	SeriesID    golem.Null[golem.UUID]    `db:"series_id" golem:"immutable"`
	FromAmount  golem.Null[golem.Decimal] `db:"from_amount" golem:"type=decimal(18,3)"`
	ToAmount    golem.Null[golem.Decimal] `db:"to_amount" golem:"type=decimal(18,3)"`
	Currency    golem.Null[string]        `db:"currency" golem:"immutable;type=varchar(3)"`
	InviteEmail golem.Null[string]        `db:"invite_email" golem:"immutable;type=varchar(254)"`
	ChangedOn   golem.Date                `db:"changed_on" golem:"immutable"`
	CreatedAt   time.Time                 `db:"created_at" golem:"default=now;readonly"`
	ReadAt      golem.Null[time.Time]     `db:"read_at"`
	DismissedAt golem.Null[time.Time]     `db:"dismissed_at"`
	Series      *RecurringSeries          `db:"-" golem:"relation=belongs_to;fields=series_id;references=id;internal"`
}

func (Alert) GolemModel() golem.ModelSpec[Alert] {
	return golem.DefineModel(
		golem.Subscriptions[Alert](),
		golem.RelationOptions(Alerts.Series).OnDelete(golem.Cascade),
		golem.GraphQL[Alert](golem.GraphQLOperations()),
	)
}

func (Alert) DefinePolicy(rules *golem.Rules[Alert], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Alerts.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, MarkAlertsRead).CanUpdateFields(own, Alerts.ReadAt)
		golem.Within(rules, DismissAlert).CanUpdateFields(own, Alerts.DismissedAt)
		for _, refresh := range []*golem.OperationRules[Alert]{golem.Within(rules, MarkRecurring), golem.Within(rules, DismissRecurring), golem.Within(rules, RestoreRecurring)} {
			refresh.CanCreate(own)
			refresh.CanUpdateFields(own, Alerts.ToAmount)
		}
	}
}

type NotificationPreference struct {
	_ struct{} `golem:"model;id=nabu.NotificationPreference;table=notification_preferences"`
	_ struct{} `golem:"unique=uq_notification_preferences_user(user_id)"`

	ID               golem.UUID `db:"id" golem:"id=nabu.NotificationPreference.ID;pk;default=uuid"`
	UserID           golem.UUID `db:"user_id" golem:"internal;immutable"`
	PriceAlertEmails bool       `db:"price_alert_emails" golem:"default=true"`
}

func (NotificationPreference) GolemModel() golem.ModelSpec[NotificationPreference] {
	return golem.DefineModel(
		golem.GraphQL[NotificationPreference](golem.GraphQLOperations()),
	)
}

func (NotificationPreference) DefinePolicy(rules *golem.Rules[NotificationPreference], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := NotificationPreferences.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, UpdateNotificationPreferences).CanCreate(own)
		golem.Within(rules, UpdateNotificationPreferences).CanUpdateFields(own, NotificationPreferences.PriceAlertEmails)
	}
}
