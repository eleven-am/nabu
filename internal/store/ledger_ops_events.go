package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/ledger"
)

type eventRow struct {
	kind             EventKind
	moveKind         MoveKind
	date             golem.Date
	amount           ledger.Amount
	currency         string
	direction        Direction
	accountID        golem.UUID
	faceRecordID     golem.UUID
	counterAccountID golem.Null[golem.UUID]
	counterLabel     string
	counterAmount    golem.Null[ledger.Amount]
	counterCurrency  golem.Null[string]
	payeeKey         string
	refundOfEventID  golem.Null[golem.UUID]
	category         eventCategory
	groupedBy        GroupReason
	doubt            EventDoubt
	status           RecordStatus
	description      string
	duplicateCopy    bool
}

type plannedEvent struct {
	row          eventRow
	members      []golem.UUID
	refundOfFace golem.Null[golem.UUID]
}

func (book ledgerBook) plannedEvents(events []ledger.Event) ([]plannedEvent, error) {
	assigned := book.categoriesOf(events)
	planned := make([]plannedEvent, len(events))
	for i, event := range events {
		var err error
		if planned[i], err = plannedEventOf(event, assigned[i]); err != nil {
			return nil, err
		}
	}
	return planned, nil
}

func plannedEventOf(event ledger.Event, category eventCategory) (plannedEvent, error) {
	date, err := golem.DateFromTime(event.Date)
	if err != nil {
		return plannedEvent{}, err
	}
	ids := uuidParser{}
	planned := plannedEvent{
		row: eventRow{
			kind:             EventKind(event.Kind),
			moveKind:         MoveKind(event.MoveKind),
			date:             date,
			amount:           event.Amount,
			currency:         event.Currency,
			direction:        Direction(event.Direction),
			accountID:        ids.parse(event.AccountID),
			faceRecordID:     ids.parse(event.FaceRecordID),
			counterAccountID: ids.parseOptional(event.CounterAccountID),
			counterLabel:     event.CounterLabel,
			payeeKey:         event.PayeeKey,
			category:         category,
			groupedBy:        GroupReason(event.GroupedBy),
			doubt:            EventDoubt(event.Doubt),
			status:           RecordStatus(event.Status),
			description:      event.Description,
		},
		refundOfFace: ids.parseOptional(event.RefundOfRecordID),
	}
	if event.CounterCurrency != "" {
		planned.row.counterAmount = golem.Null[ledger.Amount]{Value: event.CounterAmount, Valid: true}
		planned.row.counterCurrency = golem.Null[string]{Value: event.CounterCurrency, Valid: true}
	}
	for _, recordID := range event.RecordIDs {
		planned.members = append(planned.members, ids.parse(recordID))
	}
	planned.row.duplicateCopy = withheldAsCopy(planned.row, event.DuplicateCopy)
	return planned, ids.err
}

type uuidParser struct {
	err error
}

func (parser *uuidParser) parse(text string) golem.UUID {
	id, err := golem.ParseUUID(text)
	if err != nil && parser.err == nil {
		parser.err = err
	}
	return id
}

func (parser *uuidParser) parseOptional(text string) golem.Null[golem.UUID] {
	if text == "" {
		return golem.Null[golem.UUID]{}
	}
	return golem.Null[golem.UUID]{Value: parser.parse(text), Valid: true}
}

type storedEvent struct {
	id  golem.UUID
	row eventRow
}

type storedEvents struct {
	byFace     map[golem.UUID]storedEvent
	duplicates []golem.UUID
}

func storedEventsOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (storedEvents, error) {
	stored := storedEvents{byFace: map[golem.UUID]storedEvent{}}
	err := forEachPage(
		ledgerPageSize,
		func(after []golem.ReadOption[Event]) ([]golem.Row[Event], error) {
			return tx.Events.FindMany(ctx, append([]golem.ReadOption[Event]{
				Events.Where(Events.UserID.Eq(userID)), Events.OrderBy(Events.ID.Asc()), Events.Take(ledgerPageSize), Events.Select(storedEventColumns...),
			}, after...)...)
		},
		func(row golem.Row[Event]) (golem.UUID, error) { return bankingValue(row, Events.ID) },
		Events.ByID.Value,
		func(page []golem.Row[Event]) error {
			for _, row := range page {
				event, err := storedEventOf(row)
				if err != nil {
					return err
				}
				if _, seen := stored.byFace[event.row.faceRecordID]; seen {
					stored.duplicates = append(stored.duplicates, event.id)
					continue
				}
				stored.byFace[event.row.faceRecordID] = event
			}
			return nil
		},
	)
	return stored, err
}

var storedEventColumns = []golem.Selection[Event]{
	Events.ID, Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction, Events.AccountID,
	Events.FaceRecordID, Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency, Events.PayeeKey,
	Events.RefundOfEventID, Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status, Events.Description, Events.Counted,
}

func storedEventOf(row golem.Row[Event]) (storedEvent, error) {
	fields := rowFields[Event]{row: row}
	amount := required(&fields, Events.Amount)
	counterAmount := optional(&fields, Events.CounterAmount)
	event := storedEvent{
		id: required(&fields, Events.ID),
		row: eventRow{
			kind:             required(&fields, Events.Kind),
			moveKind:         required(&fields, Events.MoveKind),
			date:             required(&fields, Events.Date),
			currency:         required(&fields, Events.Currency),
			direction:        required(&fields, Events.Direction),
			accountID:        required(&fields, Events.AccountID),
			faceRecordID:     required(&fields, Events.FaceRecordID),
			counterAccountID: optional(&fields, Events.CounterAccountID),
			counterLabel:     required(&fields, Events.CounterLabel),
			counterCurrency:  optional(&fields, Events.CounterCurrency),
			payeeKey:         required(&fields, Events.PayeeKey),
			refundOfEventID:  optional(&fields, Events.RefundOfEventID),
			category:         eventCategory{id: optional(&fields, Events.CategoryID), reason: required(&fields, Events.CategoryReason)},
			groupedBy:        required(&fields, Events.GroupedBy),
			doubt:            required(&fields, Events.Doubt),
			status:           required(&fields, Events.Status),
			description:      required(&fields, Events.Description),
		},
	}
	counted := required(&fields, Events.Counted)
	if fields.err != nil {
		return storedEvent{}, fields.err
	}
	var err error
	if event.row.amount, err = ledger.ParseAmount(amount.String()); err != nil {
		return storedEvent{}, err
	}
	if counterAmount.Valid {
		event.row.counterAmount.Valid = true
		if event.row.counterAmount.Value, err = ledger.ParseAmount(counterAmount.Value.String()); err != nil {
			return storedEvent{}, err
		}
	}
	event.row.duplicateCopy = withheldAsCopy(event.row, !counted)
	return event, nil
}

type eventAssignment struct {
	kept    []golem.Null[storedEvent]
	removed []golem.UUID
}

func assignStoredEvents(planned []plannedEvent, stored storedEvents) eventAssignment {
	assignment := eventAssignment{kept: make([]golem.Null[storedEvent], len(planned)), removed: slices.Clone(stored.duplicates)}
	taken := map[golem.UUID]bool{}
	keep := func(i int, event storedEvent) {
		assignment.kept[i], taken[event.id] = golem.Null[storedEvent]{Value: event, Valid: true}, true
	}
	for i, event := range planned {
		if same, found := stored.byFace[event.row.faceRecordID]; found {
			keep(i, same)
		}
	}
	for i, event := range planned {
		for _, member := range event.members {
			if joined, found := stored.byFace[member]; found && !assignment.kept[i].Valid && !taken[joined.id] {
				keep(i, joined)
			}
		}
	}
	for _, event := range stored.byFace {
		if !taken[event.id] {
			assignment.removed = append(assignment.removed, event.id)
		}
	}
	return assignment
}

type regroupPlan struct {
	userID     golem.UUID
	planned    []plannedEvent
	assignment eventAssignment
	links      map[golem.UUID]golem.Null[golem.UUID]
}

type recordLink struct {
	recordID golem.UUID
	eventID  golem.Null[golem.UUID]
}

func (plan regroupPlan) write(ctx context.Context, system System[Principal]) (LedgerRegroup, error) {
	result := LedgerRegroup{Removed: int32(len(plan.assignment.removed))}
	err := inLedgerBatches(ctx, system, plan.assignment.removed, ledgerDeleteBatch, func(tx *SystemTx[Principal], removed []golem.UUID) error {
		_, err := tx.Events.DeleteMany(ctx, Events.ID.In(removed...))
		return err
	})
	if err != nil {
		return LedgerRegroup{}, err
	}
	current, inserted, err := plan.insertNewEvents(ctx, system)
	if err != nil {
		return LedgerRegroup{}, err
	}
	result.Inserted = inserted
	changed := plan.changedEvents(current)
	result.Updated = int32(len(changed))
	err = inLedgerBatches(ctx, system, changed, ledgerWriteBatch, func(tx *SystemTx[Principal], batch []storedEvent) error {
		for _, event := range batch {
			if err := updateEvent(ctx, tx, event.id, event.row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return LedgerRegroup{}, err
	}
	relinks := plan.relinks(current)
	result.Relinked = int32(len(relinks))
	return result, inLedgerBatches(ctx, system, relinks, ledgerWriteBatch, relinkRecords(ctx))
}

func (plan regroupPlan) insertNewEvents(ctx context.Context, system System[Principal]) ([]storedEvent, int32, error) {
	current := make([]storedEvent, len(plan.planned))
	var fresh []int
	for i, kept := range plan.assignment.kept {
		if kept.Valid {
			current[i] = kept.Value
			continue
		}
		fresh = append(fresh, i)
	}
	err := inLedgerBatches(ctx, system, fresh, ledgerWriteBatch, func(tx *SystemTx[Principal], batch []int) error {
		for _, i := range batch {
			row := plan.planned[i].row
			row.refundOfEventID = golem.Null[golem.UUID]{}
			id, err := insertEvent(ctx, tx, plan.userID, row)
			if err != nil {
				return err
			}
			current[i] = storedEvent{id: id, row: row}
		}
		return nil
	})
	return current, int32(len(fresh)), err
}

func (plan regroupPlan) changedEvents(current []storedEvent) []storedEvent {
	idOfFace := make(map[golem.UUID]golem.UUID, len(plan.planned))
	for i, event := range plan.planned {
		idOfFace[event.row.faceRecordID] = current[i].id
	}
	var changed []storedEvent
	for i, event := range plan.planned {
		if event.refundOfFace.Valid {
			event.row.refundOfEventID = golem.Null[golem.UUID]{Value: idOfFace[event.refundOfFace.Value], Valid: true}
		}
		if event.row != current[i].row {
			changed = append(changed, storedEvent{id: current[i].id, row: event.row})
		}
	}
	return changed
}

func (plan regroupPlan) relinks(current []storedEvent) []recordLink {
	wanted := make(map[golem.UUID]golem.Null[golem.UUID], len(plan.links))
	for recordID := range plan.links {
		wanted[recordID] = golem.Null[golem.UUID]{}
	}
	for i, event := range plan.planned {
		for _, member := range event.members {
			wanted[member] = golem.Null[golem.UUID]{Value: current[i].id, Valid: true}
		}
	}
	var relinks []recordLink
	for recordID, eventID := range wanted {
		if plan.links[recordID] != eventID {
			relinks = append(relinks, recordLink{recordID: recordID, eventID: eventID})
		}
	}
	return relinks
}

func inLedgerBatches[T any](ctx context.Context, system System[Principal], items []T, size int, write func(tx *SystemTx[Principal], batch []T) error) error {
	for batch := range slices.Chunk(items, size) {
		err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
			return write(tx, batch)
		}, golem.RetryConflicts(syncConflictRetries))
		if err != nil {
			return err
		}
	}
	return nil
}

func eventColumnsOf(row eventRow) (modelColumns[Event], error) {
	amount, err := golem.NewDecimal(int64(row.amount), 3)
	if err != nil {
		return modelColumns[Event]{}, err
	}
	flow := flowOf(row)
	spend, err := golem.NewDecimal(int64(flow.spend), 3)
	if err != nil {
		return modelColumns[Event]{}, err
	}
	received, err := golem.NewDecimal(int64(flow.received), 3)
	if err != nil {
		return modelColumns[Event]{}, err
	}
	var counterAmount golem.Null[golem.Decimal]
	if row.counterAmount.Valid {
		counterAmount.Valid = true
		if counterAmount.Value, err = golem.NewDecimal(int64(row.counterAmount.Value), 3); err != nil {
			return modelColumns[Event]{}, err
		}
	}
	var columns modelColumns[Event]
	putColumn(&columns, Events.Kind, row.kind)
	putColumn(&columns, Events.MoveKind, row.moveKind)
	putColumn(&columns, Events.Date, row.date)
	putColumn(&columns, Events.Week, banking.BookingWeek(row.date))
	putColumn(&columns, Events.Month, banking.BookingMonth(row.date))
	putColumn(&columns, Events.Amount, amount)
	putColumn(&columns, Events.Currency, row.currency)
	putColumn(&columns, Events.Direction, row.direction)
	putColumn(&columns, Events.AccountID, row.accountID)
	putColumn(&columns, Events.FaceRecordID, row.faceRecordID)
	putOptionalColumn(&columns, Events.CounterAccountID, row.counterAccountID)
	putColumn(&columns, Events.CounterLabel, row.counterLabel)
	putOptionalColumn(&columns, Events.CounterAmount, counterAmount)
	putOptionalColumn(&columns, Events.CounterCurrency, row.counterCurrency)
	putColumn(&columns, Events.PayeeKey, row.payeeKey)
	putOptionalColumn(&columns, Events.RefundOfEventID, row.refundOfEventID)
	putOptionalColumn(&columns, Events.CategoryID, row.category.id)
	putColumn(&columns, Events.CategoryReason, row.category.reason)
	putColumn(&columns, Events.GroupedBy, row.groupedBy)
	putColumn(&columns, Events.Doubt, row.doubt)
	putColumn(&columns, Events.Status, row.status)
	putColumn(&columns, Events.Description, row.description)
	putColumn(&columns, Events.Counted, flow.counted)
	putColumn(&columns, Events.Spend, spend)
	putColumn(&columns, Events.Received, received)
	return columns, nil
}

func insertEvent(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, row eventRow) (golem.UUID, error) {
	columns, err := eventColumnsOf(row)
	if err != nil {
		return golem.UUID{}, err
	}
	created, err := tx.Events.Create(ctx, Events.Create(append([]golem.CreateValue[Event]{Events.UserID.Create(userID)}, columns.create...)...), Events.Select(Events.ID))
	if err != nil {
		return golem.UUID{}, err
	}
	return bankingValue(created, Events.ID)
}

func updateEvent(ctx context.Context, tx *SystemTx[Principal], id golem.UUID, row eventRow) error {
	columns, err := eventColumnsOf(row)
	if err != nil {
		return err
	}
	_, err = tx.Events.Update(ctx, Events.ByID.Value(id), Events.Update(columns.update[0], columns.update[1:]...))
	return err
}

func relinkRecords(ctx context.Context) func(tx *SystemTx[Principal], batch []recordLink) error {
	return func(tx *SystemTx[Principal], batch []recordLink) error {
		byEvent := map[golem.Null[golem.UUID]][]golem.UUID{}
		for _, link := range batch {
			byEvent[link.eventID] = append(byEvent[link.eventID], link.recordID)
		}
		for eventID, recordIDs := range byEvent {
			link := Records.EventID.Null()
			if eventID.Valid {
				link = Records.EventID.Set(eventID.Value)
			}
			if _, err := tx.Records.UpdateMany(ctx, Records.ID.In(recordIDs...), Records.UpdateMany(link)); err != nil {
				return err
			}
		}
		return nil
	}
}
