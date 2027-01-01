package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

const categoryProjectionLimit = 200

// projectPayeeCategory updates the newest feed rows within Golem's mutation
// limits. Ledger moves have no payee key. The presence of a manual choice
// preserves its category even when the choice explicitly leaves it uncategorised.
// The queued regroup updates older history.
func projectPayeeCategory(ctx context.Context, tx *CallerTx[Principal], payeeKey string, chosen categoryChoice) error {
	rows, err := tx.Events.FindMany(ctx,
		Events.Where(Events.PayeeKey.Eq(payeeKey)), Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		Events.Take(categoryProjectionLimit), Events.Select(Events.ID, Events.Kind),
	)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		id, err := selectedValue(row, Events.ID)
		if err != nil {
			return err
		}
		ids[i] = id
	}
	protected, err := eventsWithCategoryChoices(ctx, tx, ids)
	if err != nil {
		return err
	}
	eligible := ids[:0]
	var category eventCategory
	for i, row := range rows {
		id := ids[i]
		kind, err := selectedValue(row, Events.Kind)
		if err != nil {
			return err
		}
		decision, _ := categories.DecideUserChoice(ledger.EventKind(kind), categoryChoice{Made: protected[id]}, chosen)
		if decision.Reason == categories.ReasonMerchantHistory {
			eligible = append(eligible, id)
			category = chosenEventCategory(decision)
		}
	}
	return projectEventCategories(ctx, tx, eligible, category)
}

type categoryEvent struct {
	face golem.UUID
	kind ledger.EventKind
}

func readCategoryEvent(ctx context.Context, tx *CallerTx[Principal], eventID golem.UUID) (categoryEvent, error) {
	row, err := tx.Events.FindUnique(ctx, Events.ByID.Value(eventID), Events.Select(Events.FaceRecordID, Events.Kind))
	if err != nil {
		return categoryEvent{}, err
	}
	fields := rowFields[Event]{row: row}
	event := categoryEvent{face: required(&fields, Events.FaceRecordID), kind: ledger.EventKind(required(&fields, Events.Kind))}
	return event, fields.err
}

func categoryEventMembers(ctx context.Context, tx *CallerTx[Principal], eventID golem.UUID) ([]golem.UUID, error) {
	rows, err := tx.Records.FindMany(ctx, Records.Where(Records.EventID.Eq(eventID)), Records.Select(Records.ID))
	if err != nil {
		return nil, err
	}
	members := make([]golem.UUID, len(rows))
	for i, row := range rows {
		if members[i], err = selectedValue(row, Records.ID); err != nil {
			return nil, err
		}
	}
	return members, nil
}

func eventsWithCategoryChoices(ctx context.Context, tx *CallerTx[Principal], events []golem.UUID) (map[golem.UUID]bool, error) {
	protected := map[golem.UUID]bool{}
	err := forEachPage(
		ledgerPageSize,
		func(after []golem.ReadOption[Record]) ([]golem.Row[Record], error) {
			return tx.Records.FindMany(ctx, append([]golem.ReadOption[Record]{
				Records.Where(Records.EventID.In(events...)), Records.OrderBy(Records.ID.Asc()), Records.Take(ledgerPageSize),
				Records.Select(Records.ID, Records.EventID),
			}, after...)...)
		},
		func(row golem.Row[Record]) (golem.UUID, error) { return selectedValue(row, Records.ID) },
		Records.ByID.Value,
		func(page []golem.Row[Record]) error { return addEventsWithCategoryChoices(ctx, tx, page, protected) },
	)
	return protected, err
}

func addEventsWithCategoryChoices(ctx context.Context, tx *CallerTx[Principal], records []golem.Row[Record], protected map[golem.UUID]bool) error {
	byRecord := make(map[golem.UUID]golem.UUID, len(records))
	ids := make([]golem.UUID, 0, len(records))
	for _, row := range records {
		fields := rowFields[Record]{row: row}
		id, eventID := required(&fields, Records.ID), required(&fields, Records.EventID)
		if fields.err != nil {
			return fields.err
		}
		ids = append(ids, id)
		byRecord[id] = eventID
	}
	return forEachPage(
		ledgerPageSize,
		func(after []golem.ReadOption[Correction]) ([]golem.Row[Correction], error) {
			where := Corrections.RecordID.In(ids...).And(Corrections.Kind.Eq(CorrectionCategory))
			return tx.Corrections.FindMany(ctx, append([]golem.ReadOption[Correction]{
				Corrections.Where(where), Corrections.OrderBy(Corrections.ID.Asc()), Corrections.Take(ledgerPageSize),
				Corrections.Select(Corrections.ID, Corrections.RecordID),
			}, after...)...)
		},
		func(row golem.Row[Correction]) (golem.UUID, error) { return selectedValue(row, Corrections.ID) },
		Corrections.ByID.Value,
		func(page []golem.Row[Correction]) error {
			for _, row := range page {
				id, err := selectedValue(row, Corrections.RecordID)
				if err != nil {
					return err
				}
				protected[byRecord[id]] = true
			}
			return nil
		},
	)
}

func projectEventCategories(ctx context.Context, tx *CallerTx[Principal], ids []golem.UUID, category eventCategory) error {
	if len(ids) == 0 {
		return nil
	}
	categoryID := Events.CategoryID.Null()
	if category.id.Valid {
		categoryID = Events.CategoryID.Set(category.id.Value)
	}
	_, err := tx.Events.UpdateMany(ctx, Events.ID.In(ids...), Events.UpdateMany(categoryID, Events.CategoryReason.Set(category.reason)))
	return err
}
