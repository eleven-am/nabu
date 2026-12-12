package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type RecurringFrequency string

const (
	RecurringMonthly   RecurringFrequency = "monthly"
	RecurringQuarterly RecurringFrequency = "quarterly"
	RecurringYearly    RecurringFrequency = "yearly"
)

func (RecurringFrequency) GolemEnum() golem.EnumSpec[RecurringFrequency] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringMonthly, golem.GraphQLValue("monthly")),
		golem.EnumValue(RecurringQuarterly, golem.GraphQLValue("quarterly")),
		golem.EnumValue(RecurringYearly, golem.GraphQLValue("yearly")),
	)
}

type RecurringStatus string

const (
	RecurringActive    RecurringStatus = "active"
	RecurringDismissed RecurringStatus = "dismissed"
)

func (RecurringStatus) GolemEnum() golem.EnumSpec[RecurringStatus] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringActive, golem.GraphQLValue("active")),
		golem.EnumValue(RecurringDismissed, golem.GraphQLValue("dismissed")),
	)
}

type RecurringPricing string

const (
	RecurringFixed   RecurringPricing = "fixed"
	RecurringVarying RecurringPricing = "varying"
)

func (RecurringPricing) GolemEnum() golem.EnumSpec[RecurringPricing] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringFixed, golem.GraphQLValue("fixed")),
		golem.EnumValue(RecurringVarying, golem.GraphQLValue("varying")),
	)
}

type RecurringStanding string

const (
	RecurringDue   RecurringStanding = "due"
	RecurringLate  RecurringStanding = "late"
	RecurringEnded RecurringStanding = "ended"
)

func (RecurringStanding) GolemEnum() golem.EnumSpec[RecurringStanding] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringDue, golem.GraphQLValue("due")),
		golem.EnumValue(RecurringLate, golem.GraphQLValue("late")),
		golem.EnumValue(RecurringEnded, golem.GraphQLValue("ended")),
	)
}

type RecurringTiming string

const (
	RecurringTimingUpcoming RecurringTiming = "upcoming"
	RecurringTimingAwaiting RecurringTiming = "awaiting"
	RecurringTimingOverdue  RecurringTiming = "overdue"
	RecurringTimingPaid     RecurringTiming = "paid"
	RecurringTimingEnded    RecurringTiming = "ended"
)

func (RecurringTiming) GolemEnum() golem.EnumSpec[RecurringTiming] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringTimingUpcoming, golem.GraphQLValue("upcoming")),
		golem.EnumValue(RecurringTimingAwaiting, golem.GraphQLValue("awaiting")),
		golem.EnumValue(RecurringTimingOverdue, golem.GraphQLValue("overdue")),
		golem.EnumValue(RecurringTimingPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(RecurringTimingEnded, golem.GraphQLValue("ended")),
	)
}

type RecurringOrigin string

const (
	RecurringDetected RecurringOrigin = "detected"
	RecurringUser     RecurringOrigin = "user"
)

func (RecurringOrigin) GolemEnum() golem.EnumSpec[RecurringOrigin] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringDetected, golem.GraphQLValue("detected")),
		golem.EnumValue(RecurringUser, golem.GraphQLValue("user")),
	)
}

type RecurringSeries struct {
	_ struct{} `golem:"model;id=nabu.RecurringSeries;table=recurring_series;graphql=RecurringSeries"`
	_ struct{} `golem:"index=idx_recurring_series_user_payee(user_id,payee_key,currency)"`

	ID             golem.UUID                `db:"id" golem:"id=nabu.RecurringSeries.ID;pk;default=uuid"`
	UserID         golem.UUID                `db:"user_id" golem:"internal;immutable"`
	PayeeKey       string                    `db:"payee_key" golem:"type=varchar(255)"`
	Currency       string                    `db:"currency" golem:"immutable;type=varchar(3)"`
	Amount         golem.Decimal             `db:"amount" golem:"type=decimal(18,3)"`
	Frequency      RecurringFrequency        `db:"frequency"`
	Status         RecurringStatus           `db:"status" golem:"default=active"`
	Origin         RecurringOrigin           `db:"origin" golem:"immutable"`
	LastSeen       golem.Date                `db:"last_seen"`
	Occurrences    int32                     `db:"occurrences"`
	PreviousAmount golem.Null[golem.Decimal] `db:"previous_amount" golem:"type=decimal(18,3)"`
	PriceChangedOn golem.Null[golem.Date]    `db:"price_changed_on"`
	CreatedAt      time.Time                 `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt      time.Time                 `db:"updated_at" golem:"updated;readonly"`
	Pricing        RecurringPricing          `db:"pricing" golem:"default=fixed"`
	AnchorOn       golem.Date                `db:"anchor_on"`
	AnchorAmount   golem.Decimal             `db:"anchor_amount" golem:"type=decimal(18,3)"`
}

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
