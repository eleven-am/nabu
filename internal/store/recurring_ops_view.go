package store

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

const (
	recurringViewOperation   = "recurringView"
	recurringEntriesRevision = "group-place-1"
	maxRecurringSearch       = 80
	maxRecurringGroups       = 6
	maxRecurringTotals       = 4
)

// RecurringShow chooses which recurring series groups the recurring view displays.
type RecurringShow string

const (
	// RecurringShowAll shows every group: to pay, paid, later, maybe and ended.
	RecurringShowAll RecurringShow = "all"
	// RecurringShowDue shows only what is due this month: to pay and paid.
	RecurringShowDue RecurringShow = "due"
	// RecurringShowMaybe shows only series that are late and may have stopped.
	RecurringShowMaybe RecurringShow = "maybe"
)

// GolemEnum registers RecurringShow as the GraphQL enum with the values "all", "due" and
// "maybe".
func (RecurringShow) GolemEnum() golem.EnumSpec[RecurringShow] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringShowAll, golem.GraphQLValue("all")),
		golem.EnumValue(RecurringShowDue, golem.GraphQLValue("due")),
		golem.EnumValue(RecurringShowMaybe, golem.GraphQLValue("maybe")),
	)
}

// RecurringGroupKind names a group of series in the recurring view.
type RecurringGroupKind string

const (
	// RecurringGroupToPay holds series still due this month.
	RecurringGroupToPay RecurringGroupKind = "to_pay"
	// RecurringGroupPaid holds series already paid this month.
	RecurringGroupPaid RecurringGroupKind = "paid"
	// RecurringGroupLater holds series not due until a later month.
	RecurringGroupLater RecurringGroupKind = "later"
	// RecurringGroupMaybe holds series that are late and may have stopped.
	RecurringGroupMaybe RecurringGroupKind = "maybe"
	// RecurringGroupEnded holds series judged to have ended.
	RecurringGroupEnded RecurringGroupKind = "ended"
	// RecurringGroupMatches holds the followed series whose name matches the search; it is the
	// only group while searching.
	RecurringGroupMatches RecurringGroupKind = "matches"
	// RecurringGroupHidden holds the series the user dismissed, listed after the other groups.
	RecurringGroupHidden RecurringGroupKind = "hidden"
)

// GolemEnum registers RecurringGroupKind as the GraphQL enum with the values "to_pay",
// "paid", "later", "maybe", "ended", "matches" and "hidden".
func (RecurringGroupKind) GolemEnum() golem.EnumSpec[RecurringGroupKind] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringGroupToPay, golem.GraphQLValue("to_pay")),
		golem.EnumValue(RecurringGroupPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(RecurringGroupLater, golem.GraphQLValue("later")),
		golem.EnumValue(RecurringGroupMaybe, golem.GraphQLValue("maybe")),
		golem.EnumValue(RecurringGroupEnded, golem.GraphQLValue("ended")),
		golem.EnumValue(RecurringGroupMatches, golem.GraphQLValue("matches")),
		golem.EnumValue(RecurringGroupHidden, golem.GraphQLValue("hidden")),
	)
}

// RecurringTotalKind names a line of the recurring view's summary.
type RecurringTotalKind string

const (
	// RecurringTotalToPay is the sum still to pay this month.
	RecurringTotalToPay RecurringTotalKind = "to_pay"
	// RecurringTotalPaid is the sum already paid this month.
	RecurringTotalPaid RecurringTotalKind = "paid"
	// RecurringTotalMonth is the sum of the whole month: paid plus still to pay.
	RecurringTotalMonth RecurringTotalKind = "month"
	// RecurringTotalMaybe is the sum of the series that are late and may have stopped.
	RecurringTotalMaybe RecurringTotalKind = "maybe"
)

// GolemEnum registers RecurringTotalKind as the GraphQL enum with the values "to_pay",
// "paid", "month" and "maybe".
func (RecurringTotalKind) GolemEnum() golem.EnumSpec[RecurringTotalKind] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringTotalToPay, golem.GraphQLValue("to_pay")),
		golem.EnumValue(RecurringTotalPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(RecurringTotalMonth, golem.GraphQLValue("month")),
		golem.EnumValue(RecurringTotalMaybe, golem.GraphQLValue("maybe")),
	)
}

// RecurringViewArgs chooses what the recurring view shows: Show picks the groups, and
// Search, up to 80 characters, narrows the series to names containing it, ignoring case.
type RecurringViewArgs struct {
	// Show selects which status of recurring series to show.
	Show RecurringShow `golem:"graphql=show"`
	// Search narrows the listed series by payee search text.
	Search golem.InputValue[string] `golem:"graphql=search"`
}

// CurrencyTotal is an amount in one currency.
type CurrencyTotal struct {
	// Currency is the currency in which the recurring amount is expressed.
	Currency string `golem:"graphql=currency"`
	// Amount is the recurring total for that currency.
	Amount golem.Decimal `golem:"graphql=amount"`
}

// RecurringEntry is one series of the recurring view with the group it is listed in.
type RecurringEntry struct {
	// Group is the display group for the recurring series.
	Group RecurringGroupKind `golem:"graphql=group"`
	// Series is the recurring series shown in this entry.
	Series golem.Row[RecurringSeries] `golem:"graphql=series"`
}

// RecurringTotal is one summary line of the recurring view: its Kind, the per-currency
// Totals (at most 20) and how many currencies were Omitted.
type RecurringTotal struct {
	// Kind identifies the type of recurring total shown.
	Kind RecurringTotalKind `golem:"graphql=kind"`
	// Totals lists totals by currency.
	Totals []CurrencyTotal `golem:"graphql=totals"`
	// Omitted counts currencies beyond the display limit.
	Omitted int32 `golem:"graphql=omitted"`
}

// RecurringViewResult is the shape of the recurring view without its entries: the first of
// the current month in the viewer's time zone, the groups shown in order, the summary lines,
// whether a search is active, and counts of matched, followed and hidden series. Empty is
// true when the user has no recurring series at all.
type RecurringViewResult struct {
	// Month is the first day of the current month in the viewer’s time zone.
	Month golem.Date `golem:"graphql=month"`
	// Groups lists the groups in display order.
	Groups []RecurringGroupKind `golem:"graphql=groups"`
	// Summary contains the per-currency recurring totals by kind.
	Summary []RecurringTotal `golem:"graphql=summary"`
	// Searching reports whether a search filter is active.
	Searching bool `golem:"graphql=searching"`
	// Matched counts series matching the view.
	Matched int32 `golem:"graphql=matched"`
	// Following counts series the user follows.
	Following int32 `golem:"graphql=following"`
	// Hidden counts series hidden from the normal view.
	Hidden int32 `golem:"graphql=hidden"`
	// Empty reports whether the user has any recurring series at all.
	Empty bool `golem:"graphql=empty"`
}

type recurringListing struct {
	view  recurring.ListView
	month golem.Date
	rows  map[golem.UUID]golem.Row[RecurringSeries]
}

// RecurringView returns the grouping, summary and counts of the calling user's recurring
// series for args; the entries themselves come from RecurringEntries. A search over 80
// characters is refused with INVALID_SEARCH. It only reads, through the Principal caller.
func RecurringView(ctx context.Context, caller *Caller[Principal], args RecurringViewArgs) (RecurringViewResult, error) {
	listing, err := recurringListingOf(ctx, caller, args)
	if err != nil {
		return RecurringViewResult{}, err
	}
	return recurringViewResultOf(listing), nil
}

var recurringEntriesInPlace = sliceKeyset[recurring.Entry, recurring.Place]{
	operation: "recurringEntries",
	keyOf:     func(entry recurring.Entry) recurring.Place { return entry.Place },
	compare:   recurring.ComparePlaces,
}

// RecurringEntries pages through the series listed by RecurringView for the same arguments,
// in group order and then by expected date, using keyset paging over request. A search over
// 80 characters is refused with INVALID_SEARCH. It only reads, through the Principal caller.
func RecurringEntries(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[RecurringViewArgs]) (golem.PageBatch[RecurringEntry], error) {
	listing, err := recurringListingOf(ctx, caller, request.Arguments())
	if err != nil {
		return golem.PageBatch[RecurringEntry]{}, err
	}
	page, err := recurringEntriesInPlace.page(listing.view.Entries, request.State(), int(request.Take()))
	if err != nil {
		return golem.PageBatch[RecurringEntry]{}, err
	}
	entries := make([]RecurringEntry, len(page.items))
	for i, entry := range page.items {
		entries[i] = RecurringEntry{Group: RecurringGroupKind(entry.Group), Series: listing.rows[entry.Series.ID]}
	}
	return pageItemsOf(page, entries), nil
}

func recurringListingOf(ctx context.Context, caller *Caller[Principal], args RecurringViewArgs) (recurringListing, error) {
	search, err := validatedRecurringSearch(args.Search)
	if err != nil {
		return recurringListing{}, err
	}
	today, err := viewerToday(ctx)
	if err != nil {
		return recurringListing{}, err
	}
	rows, err := everyRecurringSeries(ctx, caller)
	if err != nil {
		return recurringListing{}, err
	}
	listed, err := listedSeriesOf(ctx, rows)
	if err != nil {
		return recurringListing{}, err
	}
	view, err := recurring.ListViewOf(listed, recurring.Show(args.Show), search, today)
	if err != nil {
		return recurringListing{}, err
	}
	month, err := golem.NewDate(today.Year(), today.Month(), 1)
	if err != nil {
		return recurringListing{}, err
	}
	return recurringListing{view: view, month: month, rows: seriesRowsByID(rows)}, nil
}

func validatedRecurringSearch(input golem.InputValue[string]) (string, error) {
	search, _ := input.Get()
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > maxRecurringSearch {
		return "", refusal{"INVALID_SEARCH", recurringViewOperation, "search", "search can be at most 80 characters"}.err(nil)
	}
	return search, nil
}

func listedSeriesOf(ctx context.Context, rows []golem.Row[RecurringSeries]) ([]recurring.Listed, error) {
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		id, found := golem.Value(row, RecurringSerieses.ID).Get()
		if !found {
			return nil, errIncompleteSeriesRow
		}
		ids[i] = id
	}
	names, err := LoadRecurringSeriesNames(ctx, ids, RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	listed := make([]recurring.Listed, len(rows))
	for i, row := range rows {
		fields := rowFields[RecurringSeries]{row: row}
		listed[i] = recurring.Listed{
			ID:        ids[i],
			Name:      names[ids[i]],
			Currency:  required(&fields, RecurringSerieses.Currency),
			Amount:    required(&fields, RecurringSerieses.Amount),
			Hidden:    required(&fields, RecurringSerieses.Status) == RecurringDismissed,
			LastSeen:  required(&fields, RecurringSerieses.LastSeen),
			Frequency: recurring.Frequency(required(&fields, RecurringSerieses.Frequency)),
		}
		if fields.err != nil {
			return nil, errIncompleteSeriesRow
		}
	}
	return listed, nil
}

func seriesRowsByID(rows []golem.Row[RecurringSeries]) map[golem.UUID]golem.Row[RecurringSeries] {
	byID := make(map[golem.UUID]golem.Row[RecurringSeries], len(rows))
	for _, row := range rows {
		if id, found := golem.Value(row, RecurringSerieses.ID).Get(); found {
			byID[id] = row
		}
	}
	return byID
}

func recurringViewResultOf(listing recurringListing) RecurringViewResult {
	view := listing.view
	result := RecurringViewResult{
		Month:     listing.month,
		Groups:    make([]RecurringGroupKind, len(view.Groups)),
		Summary:   make([]RecurringTotal, len(view.Summary)),
		Searching: view.Searching,
		Matched:   int32(view.Matched),
		Following: int32(view.Following),
		Hidden:    int32(view.Hidden),
		Empty:     view.Empty,
	}
	for i, kind := range view.Groups {
		result.Groups[i] = RecurringGroupKind(kind)
	}
	for i, line := range view.Summary {
		totals := make([]CurrencyTotal, len(line.Totals))
		for j, total := range line.Totals {
			totals[j] = CurrencyTotal{Currency: total.Currency, Amount: total.Amount}
		}
		shown, omitted := withinBound(totals, maxSummaryCurrencies)
		result.Summary[i] = RecurringTotal{Kind: RecurringTotalKind(line.Kind), Totals: shown, Omitted: omitted}
	}
	return result
}

// WatchOwnViewSeries is the live-query scope for the recurring view's series: all of the
// actor's series. It never fails.
func WatchOwnViewSeries(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchOwnViewPayments is the live-query scope for the recurring view's payments: all of
// the actor's events. It never fails.
func WatchOwnViewPayments(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnViewPayeeIdentities is the live-query scope for the recurring view's payee
// names: all of the actor's payee identities. It never fails.
func WatchOwnViewPayeeIdentities(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchOwnViewCategories is the live-query scope for the recurring view's categories:
// all of the actor's categories. It never fails.
func WatchOwnViewCategories(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchViewLogoImages is the live-query scope for the recurring view's logo images: every
// logo image, since images are shared between users. It never fails.
func WatchViewLogoImages(context.Context, Actor, RecurringViewArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
