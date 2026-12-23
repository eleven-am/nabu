package mcpapi

import (
	"context"
	"errors"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

// maxRecurringSeries caps how many recurring charges one listing returns.
const maxRecurringSeries = 500

// errSeriesWithoutID reports a mutation result that lacks the series id.
var errSeriesWithoutID = errors.New("recurring series result does not carry its id")

// recurringChargeView is a recurring charge: its payee, frequency, current price,
// last and next expected dates, and standing (due, late or ended).
type recurringChargeView struct {
	ID           string `json:"id"`
	PayeeKey     string `json:"payee_key"`
	Frequency    string `json:"frequency"`
	Amount       string `json:"amount" jsonschema:"the current price; for a varying bill, the last amount paid"`
	Pricing      string `json:"pricing" jsonschema:"fixed when the same price is charged each time, varying for a bill whose amount changes"`
	Currency     string `json:"currency"`
	LastSeen     string `json:"last_seen"`
	NextExpected string `json:"next_expected"`
	Standing     string `json:"standing" jsonschema:"due until the next expected date, late while one missed period is still possible, ended after that"`
	Occurrences  int32  `json:"occurrences"`
	Origin       string `json:"origin" jsonschema:"detected from the history, or user when it was marked by hand"`
	Status       string `json:"status"`
}

// recurringChargesInput selects active (default) or dismissed charges.
type recurringChargesInput struct {
	Status string `json:"status,omitempty" jsonschema:"active (the default) or dismissed; list dismissed charges to find the id restore_recurring needs"`
}

type recurringChargesOutput struct {
	Charges []recurringChargeView `json:"charges"`
}

// markRecurringInput names a purchase transaction and the frequency, and optionally
// the pricing, of its recurring charge.
type markRecurringInput struct {
	EventID   string `json:"event_id" jsonschema:"the event_id of a purchase transaction, from list_transactions"`
	Frequency string `json:"frequency" jsonschema:"monthly, quarterly or yearly"`
	Pricing   string `json:"pricing,omitempty" jsonschema:"fixed or varying; omit to infer it from the payments"`
}

// seriesInput identifies a recurring charge by id.
type seriesInput struct {
	ID string `json:"id" jsonschema:"id of the recurring charge, from recurring_charges"`
}

type recurringChargeOutput struct {
	Charge recurringChargeView `json:"charge"`
}

// addRecurringTools registers recurring_charges (read-only) and the write tools
// mark_recurring, dismiss_recurring and restore_recurring.
func (s *server) addRecurringTools() {
	register(s, toolSpec{name: "recurring_charges", description: "Recurring charges: a payee charging on a schedule (monthly, quarterly or yearly) at most once per period, detected from the booked debit history or marked by the user. Detection needs three payments in consecutive periods at the same price (two a year apart for yearly), or four quiet months within 10% of each other; habits and repeat shopping are not recurring. Bills whose amount varies are marked by hand. Ended charges are listed with standing ended. Pass status dismissed to list the charges that were dismissed."}, recurringCharges)
	register(s, toolSpec{name: "mark_recurring", description: "Mark a purchase transaction as one instalment of a recurring charge with a frequency; the charge is followed from that payment in both directions. Pricing is fixed or varying, inferred when omitted. Marking a payment of an already marked charge updates it. Needs a read_write credential.", write: true}, markRecurring)
	register(s, toolSpec{name: "dismiss_recurring", description: "Dismiss a recurring charge so it is no longer listed or reminded, and never detected again. Needs a read_write credential.", write: true}, dismissRecurring)
	register(s, toolSpec{name: "restore_recurring", description: "Restore a dismissed recurring charge, by the id that recurring_charges shows when called with status dismissed. Needs a read_write credential.", write: true}, restoreRecurring)
}

// recurringCharges is the recurring_charges tool (read-only). It lists up to 500
// charges with the requested status (active by default), ordered by payee.
func recurringCharges(ctx context.Context, caller *store.Caller[store.Principal], input recurringChargesInput) (recurringChargesOutput, error) {
	status, err := parseRecurringStatus("recurring_charges", input.Status)
	if err != nil {
		return recurringChargesOutput{}, err
	}
	rows, err := caller.RecurringSerieses.FindMany(ctx,
		store.RecurringSerieses.Where(store.RecurringSerieses.Status.Eq(status)),
		store.RecurringSerieses.OrderBy(store.RecurringSerieses.PayeeKey.Asc(), store.RecurringSerieses.ID.Asc()),
		store.RecurringSerieses.Take(maxRecurringSeries),
		store.RecurringSerieses.Select(recurringColumns()...),
	)
	if err != nil {
		return recurringChargesOutput{}, err
	}
	views := make([]recurringChargeView, 0, len(rows))
	for _, row := range rows {
		view, err := recurringViewOf(ctx, row)
		if err != nil {
			return recurringChargesOutput{}, err
		}
		views = append(views, view)
	}
	return recurringChargesOutput{Charges: views}, nil
}

// markRecurring is the mark_recurring tool (write). It marks a purchase
// transaction as an instalment of a recurring charge, creating or updating the
// charge in the store, and returns the stored charge.
func markRecurring(ctx context.Context, caller *store.Caller[store.Principal], input markRecurringInput) (recurringChargeOutput, error) {
	eventID, err := parseID("mark_recurring", "event_id", input.EventID)
	if err != nil {
		return recurringChargeOutput{}, err
	}
	frequency, err := parseFrequency("mark_recurring", input.Frequency)
	if err != nil {
		return recurringChargeOutput{}, err
	}
	pricing, err := parsePricing("mark_recurring", input.Pricing)
	if err != nil {
		return recurringChargeOutput{}, err
	}
	marked, err := store.Mutate(ctx, caller, store.MarkRecurring, store.MarkRecurringArgs{EventID: eventID, Frequency: frequency, Pricing: pricing})
	if err != nil {
		return recurringChargeOutput{}, err
	}
	return storedCharge(ctx, caller, marked)
}

// dismissRecurring is the dismiss_recurring tool (write). It dismisses a charge
// and returns it in its stored state.
func dismissRecurring(ctx context.Context, caller *store.Caller[store.Principal], input seriesInput) (recurringChargeOutput, error) {
	seriesID, err := parseID("dismiss_recurring", "id", input.ID)
	if err != nil {
		return recurringChargeOutput{}, err
	}
	dismissed, err := store.Mutate(ctx, caller, store.DismissRecurring, store.DismissRecurringArgs{SeriesID: seriesID})
	if err != nil {
		return recurringChargeOutput{}, err
	}
	return storedCharge(ctx, caller, dismissed)
}

// restoreRecurring is the restore_recurring tool (write). It restores a
// dismissed charge and returns it in its stored state.
func restoreRecurring(ctx context.Context, caller *store.Caller[store.Principal], input seriesInput) (recurringChargeOutput, error) {
	seriesID, err := parseID("restore_recurring", "id", input.ID)
	if err != nil {
		return recurringChargeOutput{}, err
	}
	restored, err := store.Mutate(ctx, caller, store.RestoreRecurring, store.RestoreRecurringArgs{SeriesID: seriesID})
	if err != nil {
		return recurringChargeOutput{}, err
	}
	return storedCharge(ctx, caller, restored)
}

// storedCharge reloads a charge changed by a mutation and returns it as tool output.
func storedCharge(ctx context.Context, caller *store.Caller[store.Principal], changed golem.Row[store.RecurringSeries]) (recurringChargeOutput, error) {
	id, ok := golem.Value(changed, store.RecurringSerieses.ID).Get()
	if !ok {
		return recurringChargeOutput{}, errSeriesWithoutID
	}
	row, err := caller.RecurringSerieses.FindUnique(ctx, store.RecurringSerieses.ByID.Value(id), store.RecurringSerieses.Select(recurringColumns()...))
	if err != nil {
		return recurringChargeOutput{}, err
	}
	view, err := recurringViewOf(ctx, row)
	return recurringChargeOutput{Charge: view}, err
}

// parseRecurringStatus accepts active or dismissed; empty means active.
func parseRecurringStatus(tool, value string) (store.RecurringStatus, error) {
	switch status := store.RecurringStatus(value); status {
	case "":
		return store.RecurringActive, nil
	case store.RecurringActive, store.RecurringDismissed:
		return status, nil
	default:
		return "", invalidInput(tool, "status", "status must be active or dismissed")
	}
}

// parseFrequency accepts monthly, quarterly or yearly.
func parseFrequency(tool, value string) (store.RecurringFrequency, error) {
	frequency := store.RecurringFrequency(value)
	switch frequency {
	case store.RecurringMonthly, store.RecurringQuarterly, store.RecurringYearly:
		return frequency, nil
	default:
		return "", invalidInput(tool, "frequency", "frequency must be monthly, quarterly or yearly")
	}
}

// parsePricing accepts fixed or varying; empty leaves the pricing unset so the store infers it.
func parsePricing(tool, value string) (golem.InputValue[store.RecurringPricing], error) {
	switch pricing := store.RecurringPricing(value); pricing {
	case "":
		return golem.InputValue[store.RecurringPricing]{}, nil
	case store.RecurringFixed, store.RecurringVarying:
		return golem.InputValueOf(pricing), nil
	default:
		return golem.InputValue[store.RecurringPricing]{}, invalidInput(tool, "pricing", "pricing must be fixed or varying")
	}
}

// recurringColumns lists the series columns a recurringChargeView needs.
func recurringColumns() []golem.Selection[store.RecurringSeries] {
	return []golem.Selection[store.RecurringSeries]{
		store.RecurringSerieses.ID, store.RecurringSerieses.PayeeKey, store.RecurringSerieses.Frequency,
		store.RecurringSerieses.Amount, store.RecurringSerieses.Currency, store.RecurringSerieses.LastSeen,
		store.RecurringSerieses.Occurrences, store.RecurringSerieses.Origin, store.RecurringSerieses.Status, store.RecurringSerieses.Pricing,
	}
}

// recurringViewOf converts a series row to a view, asking the store for the
// derived next expected date and standing.
func recurringViewOf(ctx context.Context, row golem.Row[store.RecurringSeries]) (recurringChargeView, error) {
	nextExpected, err := store.RecurringSeries{}.NextExpected(ctx, row, store.RecurringSeriesFieldArgs{})
	if err != nil {
		return recurringChargeView{}, err
	}
	standing, err := store.RecurringSeries{}.Standing(ctx, row, store.RecurringSeriesFieldArgs{})
	if err != nil {
		return recurringChargeView{}, err
	}
	reader := readerOf(row)
	view := recurringChargeView{
		ID:           read(reader, store.RecurringSerieses.ID).String(),
		PayeeKey:     read(reader, store.RecurringSerieses.PayeeKey),
		Frequency:    string(read(reader, store.RecurringSerieses.Frequency)),
		Amount:       formatAmount(read(reader, store.RecurringSerieses.Amount)),
		Pricing:      string(read(reader, store.RecurringSerieses.Pricing)),
		Currency:     read(reader, store.RecurringSerieses.Currency),
		LastSeen:     read(reader, store.RecurringSerieses.LastSeen).String(),
		NextExpected: nextExpected.String(),
		Standing:     string(standing),
		Occurrences:  read(reader, store.RecurringSerieses.Occurrences),
		Origin:       string(read(reader, store.RecurringSerieses.Origin)),
		Status:       string(read(reader, store.RecurringSerieses.Status)),
	}
	return view, reader.err()
}
