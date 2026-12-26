package mcpapi

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

// eventDetails holds the lookups, loaded once per page, that turn event rows into
// transaction views: category, payee and account names, bank lines and recurring
// charges, each keyed by id.
type eventDetails struct {
	categories map[golem.UUID]string
	payees     map[golem.UUID]string
	accounts   map[golem.UUID]store.AccountName
	lines      map[golem.UUID][]bankLineView
	recurring  map[golem.UUID]*recurringLinkView
}

// eventViews converts event rows into transaction views, loading names, bank
// lines and recurring links for the whole page in one pass.
func eventViews(ctx context.Context, caller *store.Caller[store.Principal], rows []golem.Row[store.Event]) ([]transactionView, error) {
	ids, err := eventIDs(rows)
	if err != nil {
		return nil, err
	}
	details, err := loadEventDetails(ctx, caller, ids)
	if err != nil {
		return nil, err
	}
	views := make([]transactionView, 0, len(rows))
	for _, row := range rows {
		view, err := eventViewOf(row, details)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

// loadEventDetails loads the lookups for the events with the given ids.
func loadEventDetails(ctx context.Context, caller *store.Caller[store.Principal], ids []golem.UUID) (eventDetails, error) {
	var details eventDetails
	var err error
	if details.categories, err = categoryNames(ctx, caller); err != nil {
		return details, err
	}
	if details.payees, err = store.LoadEventPayeeNames(ctx, ids, store.PayeeFieldArgs{}); err != nil {
		return details, err
	}
	if details.accounts, err = store.AccountNames(ctx, caller); err != nil {
		return details, err
	}
	if details.lines, err = bankLinesOf(ctx, caller, ids, details.accounts); err != nil {
		return details, err
	}
	details.recurring, err = recurringLinksOf(ctx, caller, ids)
	return details, err
}

// eventIDs returns the ids of the event rows.
func eventIDs(rows []golem.Row[store.Event]) ([]golem.UUID, error) {
	ids := make([]golem.UUID, 0, len(rows))
	for _, row := range rows {
		reader := readerOf(row)
		id := read(reader, store.Events.ID)
		if err := reader.err(); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// eventViewOf builds one transaction view from an event row and the preloaded
// details. Category and counter-account fields are set only when the event has them.
func eventViewOf(row golem.Row[store.Event], details eventDetails) (transactionView, error) {
	reader := readerOf(row)
	id := read(reader, store.Events.ID)
	accountID := read(reader, store.Events.AccountID)
	view := transactionView{
		EventID:        id.String(),
		AccountID:      accountID.String(),
		AccountName:    details.accounts[accountID].DisplayName,
		Date:           read(reader, store.Events.Date).String(),
		Kind:           string(read(reader, store.Events.Kind)),
		MoveKind:       string(read(reader, store.Events.MoveKind)),
		Amount:         formatAmount(read(reader, store.Events.Amount)),
		Currency:       read(reader, store.Events.Currency),
		Direction:      string(read(reader, store.Events.Direction)),
		CounterLabel:   read(reader, store.Events.CounterLabel),
		PayeeKey:       read(reader, store.Events.PayeeKey),
		PayeeName:      details.payees[id],
		CategoryReason: string(read(reader, store.Events.CategoryReason)),
		Doubt:          string(read(reader, store.Events.Doubt)),
		Description:    read(reader, store.Events.Description),
		Recurring:      details.recurring[id],
		BankLines:      details.lines[id],
	}
	if categoryID, categorised := readOptional(reader, store.Events.CategoryID); categorised {
		view.CategoryID, view.Category = categoryID.String(), details.categories[categoryID]
	}
	if counterAccount, present := readOptional(reader, store.Events.CounterAccountID); present {
		view.CounterAccountID, view.CounterAccountName = counterAccount.String(), details.accounts[counterAccount].DisplayName
	}
	if counterAmount, present := readOptional(reader, store.Events.CounterAmount); present {
		view.CounterAmount = formatAmount(counterAmount)
	}
	view.CounterCurrency, _ = readOptional(reader, store.Events.CounterCurrency)
	return view, reader.err()
}

// bankLinesOf returns the bank lines of each of the events, oldest first, with
// the name of the account each is on.
func bankLinesOf(ctx context.Context, caller *store.Caller[store.Principal], eventIDs []golem.UUID, accounts map[golem.UUID]store.AccountName) (map[golem.UUID][]bankLineView, error) {
	lines := make(map[golem.UUID][]bankLineView, len(eventIDs))
	if len(eventIDs) == 0 {
		return lines, nil
	}
	rows, err := caller.Records.FindMany(ctx,
		store.Records.Where(store.Records.EventID.In(eventIDs...)),
		store.Records.OrderBy(store.Records.EffectiveDate.Asc(), store.Records.ID.Asc()),
		store.Records.Select(store.Records.ID, store.Records.EventID, store.Records.AccountID, store.Records.EffectiveDate,
			store.Records.Amount, store.Records.Currency, store.Records.Direction, store.Records.RemittanceInformation))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		reader := readerOf(row)
		eventID, _ := readOptional(reader, store.Records.EventID)
		accountID := read(reader, store.Records.AccountID)
		lines[eventID] = append(lines[eventID], bankLineView{
			ID:          read(reader, store.Records.ID).String(),
			AccountID:   accountID.String(),
			AccountName: accounts[accountID].DisplayName,
			Date:        read(reader, store.Records.EffectiveDate).String(),
			Amount:      formatAmount(read(reader, store.Records.Amount)),
			Currency:    read(reader, store.Records.Currency),
			Direction:   string(read(reader, store.Records.Direction)),
			Remittance:  read(reader, store.Records.RemittanceInformation),
		})
		if err := reader.err(); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// recurringLinksOf returns, for each event that belongs to a recurring charge, a
// link giving the charge's id, name and frequency.
func recurringLinksOf(ctx context.Context, caller *store.Caller[store.Principal], eventIDs []golem.UUID) (map[golem.UUID]*recurringLinkView, error) {
	holding, err := store.SeriesHoldingEvents(ctx, caller, eventIDs)
	if err != nil {
		return nil, err
	}
	links := make(map[golem.UUID]*recurringLinkView, len(holding))
	if len(holding) == 0 {
		return links, nil
	}
	seriesIDs := make([]golem.UUID, 0, len(holding))
	for _, seriesID := range holding {
		if !slices.Contains(seriesIDs, seriesID) {
			seriesIDs = append(seriesIDs, seriesID)
		}
	}
	names, err := store.LoadRecurringSeriesNames(ctx, seriesIDs, store.RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	rows, err := caller.RecurringSerieses.FindMany(ctx,
		store.RecurringSerieses.Where(store.RecurringSerieses.ID.In(seriesIDs...)),
		store.RecurringSerieses.Select(store.RecurringSerieses.ID, store.RecurringSerieses.Frequency))
	if err != nil {
		return nil, err
	}
	linkOfSeries := make(map[golem.UUID]*recurringLinkView, len(rows))
	for _, row := range rows {
		reader := readerOf(row)
		seriesID := read(reader, store.RecurringSerieses.ID)
		frequency := read(reader, store.RecurringSerieses.Frequency)
		if err := reader.err(); err != nil {
			return nil, err
		}
		linkOfSeries[seriesID] = &recurringLinkView{ID: seriesID.String(), Name: names[seriesID], Frequency: string(frequency)}
	}
	for eventID, seriesID := range holding {
		if link, found := linkOfSeries[seriesID]; found {
			links[eventID] = link
		}
	}
	return links, nil
}
