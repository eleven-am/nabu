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

type RecurringShow string

const (
	RecurringShowAll   RecurringShow = "all"
	RecurringShowDue   RecurringShow = "due"
	RecurringShowMaybe RecurringShow = "maybe"
)

func (RecurringShow) GolemEnum() golem.EnumSpec[RecurringShow] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringShowAll, golem.GraphQLValue("all")),
		golem.EnumValue(RecurringShowDue, golem.GraphQLValue("due")),
		golem.EnumValue(RecurringShowMaybe, golem.GraphQLValue("maybe")),
	)
}

type RecurringGroupKind string

const (
	RecurringGroupToPay   RecurringGroupKind = "to_pay"
	RecurringGroupPaid    RecurringGroupKind = "paid"
	RecurringGroupLater   RecurringGroupKind = "later"
	RecurringGroupMaybe   RecurringGroupKind = "maybe"
	RecurringGroupEnded   RecurringGroupKind = "ended"
	RecurringGroupMatches RecurringGroupKind = "matches"
	RecurringGroupHidden  RecurringGroupKind = "hidden"
)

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

type RecurringTotalKind string

const (
	RecurringTotalToPay RecurringTotalKind = "to_pay"
	RecurringTotalPaid  RecurringTotalKind = "paid"
	RecurringTotalMonth RecurringTotalKind = "month"
	RecurringTotalMaybe RecurringTotalKind = "maybe"
)

func (RecurringTotalKind) GolemEnum() golem.EnumSpec[RecurringTotalKind] {
	return golem.DefineEnum(
		golem.EnumValue(RecurringTotalToPay, golem.GraphQLValue("to_pay")),
		golem.EnumValue(RecurringTotalPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(RecurringTotalMonth, golem.GraphQLValue("month")),
		golem.EnumValue(RecurringTotalMaybe, golem.GraphQLValue("maybe")),
	)
}

type RecurringViewArgs struct {
	Show   RecurringShow            `golem:"graphql=show"`
	Search golem.InputValue[string] `golem:"graphql=search"`
}

type CurrencyTotal struct {
	Currency string        `golem:"graphql=currency"`
	Amount   golem.Decimal `golem:"graphql=amount"`
}

type RecurringEntry struct {
	Group  RecurringGroupKind         `golem:"graphql=group"`
	Series golem.Row[RecurringSeries] `golem:"graphql=series"`
}

type RecurringTotal struct {
	Kind    RecurringTotalKind `golem:"graphql=kind"`
	Totals  []CurrencyTotal    `golem:"graphql=totals"`
	Omitted int32              `golem:"graphql=omitted"`
}

type RecurringViewResult struct {
	Month     golem.Date           `golem:"graphql=month"`
	Groups    []RecurringGroupKind `golem:"graphql=groups"`
	Summary   []RecurringTotal     `golem:"graphql=summary"`
	Searching bool                 `golem:"graphql=searching"`
	Matched   int32                `golem:"graphql=matched"`
	Following int32                `golem:"graphql=following"`
	Hidden    int32                `golem:"graphql=hidden"`
	Empty     bool                 `golem:"graphql=empty"`
}

type recurringListing struct {
	view  recurring.ListView
	month golem.Date
	rows  map[golem.UUID]golem.Row[RecurringSeries]
}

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

func WatchOwnViewSeries(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

func WatchOwnViewPayments(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnViewPayeeIdentities(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

func WatchOwnViewCategories(_ context.Context, actor Actor, _ RecurringViewArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchViewLogoImages(context.Context, Actor, RecurringViewArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
