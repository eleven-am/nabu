package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func projectPayeeCategory(ctx context.Context, tx *CallerTx[Principal], payeeKey string, category eventCategory) error {
	// Prioritise the newest transaction feed rows and keep the mutation within
	// Golem's write limits. The queued regroup updates the rest of the history.
	where := Events.PayeeKey.Eq(payeeKey).And(Events.Kind.Ne(EventMove))
	rows, err := tx.Events.FindMany(ctx,
		Events.Where(where), Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		Events.Take(ledgerWriteBatch), Events.Select(Events.ID),
	)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		id, err := bankingValue(row, Events.ID)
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
	for _, id := range ids {
		if !protected[id] {
			eligible = append(eligible, id)
		}
	}
	return projectEventCategories(ctx, tx, eligible, category)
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
		func(row golem.Row[Record]) (golem.UUID, error) { return bankingValue(row, Records.ID) },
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
		func(row golem.Row[Correction]) (golem.UUID, error) { return bankingValue(row, Corrections.ID) },
		Corrections.ByID.Value,
		func(page []golem.Row[Correction]) error {
			for _, row := range page {
				id, err := bankingValue(row, Corrections.RecordID)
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
