package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

type seriesMerchant struct {
	userID   golem.UUID
	payeeKey string
	currency string
	lastSeen golem.Date
}

// LoadRecurringSeriesCategories is the batch loader for a recurring series' category: for
// each series ID it returns the category of the series' most recent payment, or nil when
// that payment has no category or the category is not the series owner's. Every requested
// ID has an entry. It reads as the System and returns ErrSystemNotBound when none is bound.
// The args are unused.
func LoadRecurringSeriesCategories(ctx context.Context, seriesIDs []golem.UUID, _ RecurringSeriesFieldArgs) (map[golem.UUID]*CategoryRef, error) {
	categories := make(map[golem.UUID]*CategoryRef, len(seriesIDs))
	for _, seriesID := range seriesIDs {
		categories[seriesID] = nil
	}
	if len(seriesIDs) == 0 {
		return categories, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	merchants, err := seriesMerchants(ctx, system, seriesIDs)
	if err != nil {
		return nil, err
	}
	payments, err := lastPayments(ctx, system, merchants)
	if err != nil {
		return nil, err
	}
	refs, err := ownedCategoryRefs(ctx, system, merchants, payments)
	if err != nil {
		return nil, err
	}
	for seriesID, merchant := range merchants {
		category := payments[merchant].category
		if ref, found := refs[ownedCategory{userID: merchant.userID, categoryID: category.Value}]; category.Valid && found {
			categories[seriesID] = &ref
		}
	}
	return categories, nil
}

type ownedCategory struct {
	userID     golem.UUID
	categoryID golem.UUID
}

func ownedCategoryRefs(ctx context.Context, system System[Principal], merchants map[golem.UUID]seriesMerchant, payments map[seriesMerchant]lastPayment) (map[ownedCategory]CategoryRef, error) {
	var userIDs, categoryIDs []golem.UUID
	for _, merchant := range merchants {
		if category := payments[merchant].category; category.Valid {
			userIDs, categoryIDs = append(userIDs, merchant.userID), append(categoryIDs, category.Value)
		}
	}
	refs := make(map[ownedCategory]CategoryRef, len(categoryIDs))
	if len(categoryIDs) == 0 {
		return refs, nil
	}
	rows, err := system.Categories.FindMany(ctx, Categories.Where(golem.And(Categories.UserID.In(userIDs...), Categories.ID.In(categoryIDs...))), Categories.Take(len(categoryIDs)))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		userID, hasUser := golem.Value(row, Categories.UserID).Get()
		if !hasUser {
			return nil, errIncompleteRow
		}
		ref, err := categoryRefOf(row)
		if err != nil {
			return nil, err
		}
		refs[ownedCategory{userID: userID, categoryID: ref.ID}] = ref
	}
	return refs, nil
}

func seriesMerchants(ctx context.Context, system System[Principal], seriesIDs []golem.UUID) (map[golem.UUID]seriesMerchant, error) {
	rows, err := system.RecurringSerieses.FindMany(ctx,
		RecurringSerieses.Where(RecurringSerieses.ID.In(seriesIDs...)),
		RecurringSerieses.Take(len(seriesIDs)),
		RecurringSerieses.Select(RecurringSerieses.ID, RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency, RecurringSerieses.LastSeen),
	)
	if err != nil {
		return nil, err
	}
	merchants := make(map[golem.UUID]seriesMerchant, len(rows))
	for _, row := range rows {
		id, hasID := golem.Value(row, RecurringSerieses.ID).Get()
		userID, hasUser := golem.Value(row, RecurringSerieses.UserID).Get()
		payeeKey, hasPayee := golem.Value(row, RecurringSerieses.PayeeKey).Get()
		currency, hasCurrency := golem.Value(row, RecurringSerieses.Currency).Get()
		lastSeen, hasLastSeen := golem.Value(row, RecurringSerieses.LastSeen).Get()
		if !hasID || !hasUser || !hasPayee || !hasCurrency || !hasLastSeen {
			return nil, errIncompleteSeriesRow
		}
		merchants[id] = seriesMerchant{userID: userID, payeeKey: payeeKey, currency: currency, lastSeen: lastSeen}
	}
	return merchants, nil
}

func categoryRefOf(row golem.Row[Category]) (CategoryRef, error) {
	id, hasID := golem.Value(row, Categories.ID).Get()
	name, hasName := golem.Value(row, Categories.Name).Get()
	color, hasColor := golem.Value(row, Categories.Color).Get()
	if !hasID || !hasName || !hasColor {
		return CategoryRef{}, errIncompleteRow
	}
	ref := CategoryRef{ID: id, Name: name, Color: color}
	if builtinKey, builtin := golem.Value(row, Categories.BuiltinKey).Get(); builtin {
		ref.BuiltinKey = &builtinKey
	}
	return ref, nil
}
