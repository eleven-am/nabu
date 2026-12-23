package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// AlertKind names what an Alert reports to the user.
type AlertKind string

const (
	// AlertPriceIncrease reports that a tracked recurring payment now costs more than it did. It carries the series, both amounts and the currency.
	AlertPriceIncrease AlertKind = "price_increase"
	// AlertInviteLocked reports to the admin who created an invite that it was locked after too many failed redemption attempts. It carries the invited email.
	AlertInviteLocked AlertKind = "invite_locked"
)

// GolemEnum declares the GraphQL values of AlertKind.
func (AlertKind) GolemEnum() golem.EnumSpec[AlertKind] {
	return golem.DefineEnum(
		golem.EnumValue(AlertPriceIncrease, golem.GraphQLValue("price_increase")),
		golem.EnumValue(AlertInviteLocked, golem.GraphQLValue("invite_locked")),
	)
}

// Alert is one notification shown to a single user, raised by a background job rather than by the user.
//
// A price alert is unique per user, series and change day, so a series raises at most one alert for each day its price changed. Only the read and dismissed marks and the latest price are ever changed after creation.
type Alert struct {
	_ struct{} `golem:"model;id=nabu.Alert;table=alerts;graphql=Alert"`
	_ struct{} `golem:"unique=uq_alerts_user_series_changed_on(user_id,series_id,changed_on)"`

	// ID identifies the alert.
	ID golem.UUID `db:"id" golem:"id=nabu.Alert.ID;pk;default=uuid"`
	// UserID is the user who owns and may read the alert.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// Kind says which of the nullable fields below are populated.
	Kind AlertKind `db:"kind" golem:"immutable"`
	// SeriesID is the recurring series that changed price; null for an invite alert.
	SeriesID golem.Null[golem.UUID] `db:"series_id" golem:"immutable"`
	// FromAmount is the series price before the change; null for an invite alert.
	FromAmount golem.Null[golem.Decimal] `db:"from_amount" golem:"type=decimal(18,3)"`
	// ToAmount is the series price after the change; null for an invite alert. It is refreshed when the series changes price again on the same day.
	ToAmount golem.Null[golem.Decimal] `db:"to_amount" golem:"type=decimal(18,3)"`
	// Currency is the currency of FromAmount and ToAmount; null for an invite alert.
	Currency golem.Null[string] `db:"currency" golem:"immutable;type=varchar(3)"`
	// InviteEmail is the address the locked invite was issued to; null for a price alert.
	InviteEmail golem.Null[string] `db:"invite_email" golem:"immutable;type=varchar(254)"`
	// ChangedOn is the day the price changed, or the day the invite was locked.
	ChangedOn golem.Date `db:"changed_on" golem:"immutable"`
	// CreatedAt is when the alert was raised.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// ReadAt is when the user marked the alert read; null while unread.
	ReadAt golem.Null[time.Time] `db:"read_at"`
	// DismissedAt is when the user dismissed the alert; null while it is still shown.
	DismissedAt golem.Null[time.Time] `db:"dismissed_at"`
	// Series is the recurring series behind a price alert. Deleting the series deletes its alerts.
	Series *RecurringSeries `db:"-" golem:"relation=belongs_to;fields=series_id;references=id;internal"`
}

// GolemModel declares live subscriptions, the series relation (alerts cascade with their series) and the full set of GraphQL operations for Alert.
func (Alert) GolemModel() golem.ModelSpec[Alert] {
	return golem.DefineModel(
		golem.Subscriptions[Alert](),
		golem.RelationOptions(Alerts.Series).OnDelete(golem.Cascade),
		golem.GraphQL[Alert](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own alerts. A read-write credential may additionally mark alerts read, dismiss them, and let the recurring-series operations raise alerts and refresh their latest price.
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

// NotificationPreference holds one user's notification choices. There is at most one row per user; a user without a row has every notification enabled.
type NotificationPreference struct {
	_ struct{} `golem:"model;id=nabu.NotificationPreference;table=notification_preferences"`
	_ struct{} `golem:"unique=uq_notification_preferences_user(user_id)"`

	// ID identifies the preference row.
	ID golem.UUID `db:"id" golem:"id=nabu.NotificationPreference.ID;pk;default=uuid"`
	// UserID is the user the preferences belong to; unique across rows.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// PriceAlertEmails is whether a price increase is also sent to the user by email.
	PriceAlertEmails bool `db:"price_alert_emails" golem:"default=true"`
}

// GolemModel declares the GraphQL operations for NotificationPreference.
func (NotificationPreference) GolemModel() golem.ModelSpec[NotificationPreference] {
	return golem.DefineModel(
		golem.GraphQL[NotificationPreference](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own preferences; UpdateNotificationPreferences, under a read-write credential, may create the row and change PriceAlertEmails.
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
