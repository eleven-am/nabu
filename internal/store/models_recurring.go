package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// RecurringFrequency is how often a recurring payment is taken.
type RecurringFrequency string

const (
	// RecurringMonthly is a payment taken every month.
	RecurringMonthly RecurringFrequency = "monthly"
	// RecurringQuarterly is a payment taken every three months.
	RecurringQuarterly RecurringFrequency = "quarterly"
	// RecurringYearly is a payment taken once a year.
	RecurringYearly RecurringFrequency = "yearly"
)

// GolemEnum declares the GraphQL values of RecurringFrequency.
func (RecurringFrequency) GolemEnum() golem.EnumSpec[RecurringFrequency] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringMonthly, golem.GraphQLValue("monthly")),
		golem.EnumValue(RecurringQuarterly, golem.GraphQLValue("quarterly")),
		golem.EnumValue(RecurringYearly, golem.GraphQLValue("yearly")),
	)
}

// RecurringStatus is whether the user still wants a series tracked.
type RecurringStatus string

const (
	// RecurringActive is a series that is tracked and shown.
	RecurringActive RecurringStatus = "active"
	// RecurringDismissed is a series the user dismissed; it is kept so detection does not suggest it again.
	RecurringDismissed RecurringStatus = "dismissed"
)

// GolemEnum declares the GraphQL values of RecurringStatus.
func (RecurringStatus) GolemEnum() golem.EnumSpec[RecurringStatus] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringActive, golem.GraphQLValue("active")),
		golem.EnumValue(RecurringDismissed, golem.GraphQLValue("dismissed")),
	)
}

// RecurringPricing says whether the amounts of a series are expected to repeat.
type RecurringPricing string

const (
	// RecurringFixed is a series whose charges repeat the same amount, so a change of amount is a price change.
	RecurringFixed RecurringPricing = "fixed"
	// RecurringVarying is a series whose amount changes from charge to charge, such as a utility bill; changes raise no price alert.
	RecurringVarying RecurringPricing = "varying"
)

// GolemEnum declares the GraphQL values of RecurringPricing.
func (RecurringPricing) GolemEnum() golem.EnumSpec[RecurringPricing] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringFixed, golem.GraphQLValue("fixed")),
		golem.EnumValue(RecurringVarying, golem.GraphQLValue("varying")),
	)
}

// RecurringStanding is where a series stands relative to today, computed from its last charge and frequency. It is derived when queried and never stored.
type RecurringStanding string

const (
	// RecurringDue is a series whose last charge is recent enough that the next is not yet late.
	RecurringDue RecurringStanding = "due"
	// RecurringLate is a series whose next charge is overdue but within the grace period.
	RecurringLate RecurringStanding = "late"
	// RecurringEnded is a series with no charge for so long that it is treated as over.
	RecurringEnded RecurringStanding = "ended"
)

// GolemEnum declares the GraphQL values of RecurringStanding.
func (RecurringStanding) GolemEnum() golem.EnumSpec[RecurringStanding] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringDue, golem.GraphQLValue("due")),
		golem.EnumValue(RecurringLate, golem.GraphQLValue("late")),
		golem.EnumValue(RecurringEnded, golem.GraphQLValue("ended")),
	)
}

// RecurringTiming is where a series stands in the current month, computed from its last charge and frequency. It is derived when queried and never stored.
type RecurringTiming string

const (
	// RecurringTimingUpcoming is a series whose next expected charge is after today.
	RecurringTimingUpcoming RecurringTiming = "upcoming"
	// RecurringTimingAwaiting is a series whose expected date has passed this month without the charge arriving yet.
	RecurringTimingAwaiting RecurringTiming = "awaiting"
	// RecurringTimingOverdue is a series whose charge is late.
	RecurringTimingOverdue RecurringTiming = "overdue"
	// RecurringTimingPaid is a series already charged this month.
	RecurringTimingPaid RecurringTiming = "paid"
	// RecurringTimingEnded is a series treated as over.
	RecurringTimingEnded RecurringTiming = "ended"
)

// GolemEnum declares the GraphQL values of RecurringTiming.
func (RecurringTiming) GolemEnum() golem.EnumSpec[RecurringTiming] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringTimingUpcoming, golem.GraphQLValue("upcoming")),
		golem.EnumValue(RecurringTimingAwaiting, golem.GraphQLValue("awaiting")),
		golem.EnumValue(RecurringTimingOverdue, golem.GraphQLValue("overdue")),
		golem.EnumValue(RecurringTimingPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(RecurringTimingEnded, golem.GraphQLValue("ended")),
	)
}

// RecurringOrigin says who started tracking a series.
type RecurringOrigin string

const (
	// RecurringDetected is a series found automatically from repeated charges.
	RecurringDetected RecurringOrigin = "detected"
	// RecurringUser is a series the user marked themselves.
	RecurringUser RecurringOrigin = "user"
)

// GolemEnum declares the GraphQL values of RecurringOrigin.
func (RecurringOrigin) GolemEnum() golem.EnumSpec[RecurringOrigin] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringDetected, golem.GraphQLValue("detected")),
		golem.EnumValue(RecurringUser, golem.GraphQLValue("user")),
	)
}

// RecurringSeries is a scheduled payment a user pays on a regular rhythm, such as rent or a subscription, tracked per payee and currency. Series are found automatically from repeated charges or marked by the user, and are refreshed whenever new charges arrive.
//
// The series stores only what cannot be recomputed cheaply; where it stands today is derived from LastSeen and Frequency.
type RecurringSeries struct {
	_ struct{} `golem:"model;id=nabu.RecurringSeries;table=recurring_series;graphql=RecurringSeries"`
	_ struct{} `golem:"index=idx_recurring_series_user_payee(user_id,payee_key,currency)"`

	// ID identifies this recurring series.
	ID golem.UUID `db:"id" golem:"id=nabu.RecurringSeries.ID;pk;default=uuid"`
	// UserID is the user who pays the series.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// PayeeKey is the payee the series is paid to, matching Event.PayeeKey.
	PayeeKey string `db:"payee_key" golem:"type=varchar(255)"`
	// Currency is the ISO 4217 currency of the charges.
	Currency string `db:"currency" golem:"immutable;type=varchar(3)"`
	// Amount is the current charge.
	Amount golem.Decimal `db:"amount" golem:"type=decimal(18,3)"`
	// Frequency is how often the series is charged.
	Frequency RecurringFrequency `db:"frequency"`
	// Status is whether the series is tracked or dismissed.
	Status RecurringStatus `db:"status" golem:"default=active"`
	// Origin is whether the series was detected or marked by the user.
	Origin RecurringOrigin `db:"origin" golem:"immutable"`
	// LastSeen is the booking day of the series' latest charge.
	LastSeen golem.Date `db:"last_seen"`
	// Occurrences is how many charges have been matched to the series.
	Occurrences int32 `db:"occurrences"`
	// PreviousAmount is the charge before the latest price change; null while the price never changed.
	PreviousAmount golem.Null[golem.Decimal] `db:"previous_amount" golem:"type=decimal(18,3)"`
	// PriceChangedOn is the day of the latest price change; null while the price never changed.
	PriceChangedOn golem.Null[golem.Date] `db:"price_changed_on"`
	// CreatedAt is when this recurring series was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when this recurring series was last updated.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// Pricing is whether the amount is expected to repeat.
	Pricing RecurringPricing `db:"pricing" golem:"default=fixed"`
	// AnchorOn is the booking day of a charge known to belong to the series; matching starts from it, so charges are followed forwards and backwards from a known point.
	AnchorOn golem.Date `db:"anchor_on"`
	// AnchorAmount is the amount of the charge at AnchorOn.
	AnchorAmount golem.Decimal `db:"anchor_amount" golem:"type=decimal(18,3)"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, and the GraphQL find operations, exposed as recurringSeries and recurringSeriesById.
func (RecurringSeries) GolemModel() golem.ModelSpec[RecurringSeries] {
	return golem.DefineModel(
		golem.Subscriptions[RecurringSeries](
			golem.DeleteSnapshot(RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.Amount,
				RecurringSerieses.Frequency, RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences, RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn,
				RecurringSerieses.Pricing, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount),
		),
		golem.GraphQL[RecurringSeries](
			golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany),
			golem.GraphQLPlural("RecurringSeriesList"),
			golem.GraphQLRoots(golem.GraphQLRootNames{FindOne: "recurringSeriesById", FindMany: "recurringSeries"}),
		),
	)
}

// DefinePolicy lets an authenticated user read their own series. A read-write credential may create, delete and refresh series through MarkRecurring, DismissRecurring and RestoreRecurring; only MarkRecurring may set the pricing and anchor.
func (RecurringSeries) DefinePolicy(rules *golem.Rules[RecurringSeries], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := RecurringSerieses.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if !writable(actor) {
		return
	}
	for _, refresh := range []*golem.OperationRules[RecurringSeries]{golem.Within(rules, MarkRecurring), golem.Within(rules, DismissRecurring), golem.Within(rules, RestoreRecurring)} {
		refresh.CanCreate(own)
		refresh.CanDelete(own)
		refresh.CanUpdateFields(own, RecurringSerieses.PayeeKey, RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.LastSeen,
			RecurringSerieses.Occurrences, RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn, RecurringSerieses.Status)
	}
	golem.Within(rules, MarkRecurring).CanUpdateFields(own, RecurringSerieses.Pricing, RecurringSerieses.AnchorOn, RecurringSerieses.AnchorAmount)
}
