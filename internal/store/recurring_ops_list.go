package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

const (
	recurringListOperation = "recurringList"
	recurringListRevision  = "last-seen-desc-id-asc-1"
)

var seriesLastSeenFirst = rowKeyset[RecurringSeries, golem.Date]{
	operation: recurringListOperation,
	leading:   RecurringSerieses.LastSeen,
	id:        RecurringSerieses.ID,
	order:     RecurringSerieses.OrderBy(RecurringSerieses.LastSeen.Desc(), RecurringSerieses.ID.Asc()),
	text:      dateText,
}

func RecurringList(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[RecurringListArgs]) (golem.PageBatch[golem.Row[RecurringSeries]], error) {
	filter, err := recurringListFilter(request.Arguments())
	if err != nil {
		return golem.PageBatch[golem.Row[RecurringSeries]]{}, err
	}
	return seriesLastSeenFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[RecurringSeries]) ([]golem.Row[RecurringSeries], error) {
		return caller.RecurringSerieses.FindMany(ctx, append(options, RecurringSerieses.Where(filter), recurringSeriesView())...)
	})
}

func everyRecurringSeries(ctx context.Context, caller *Caller[Principal]) ([]golem.Row[RecurringSeries], error) {
	return readAllPages(
		recurringPageSize,
		func(after []golem.ReadOption[RecurringSeries]) ([]golem.Row[RecurringSeries], error) {
			return caller.RecurringSerieses.FindMany(ctx, append([]golem.ReadOption[RecurringSeries]{
				RecurringSerieses.Where(golem.All[RecurringSeries]()),
				RecurringSerieses.OrderBy(RecurringSerieses.LastSeen.Desc(), RecurringSerieses.ID.Asc()),
				RecurringSerieses.Take(recurringPageSize),
				recurringSeriesView(),
			}, after...)...)
		},
		func(row golem.Row[RecurringSeries]) (golem.UUID, error) {
			return bankingValue(row, RecurringSerieses.ID)
		},
		RecurringSerieses.ByID.Value,
	)
}

func recurringSeriesView() golem.Projection[RecurringSeries] {
	return RecurringSerieses.Select(
		RecurringSerieses.ID, RecurringSerieses.UserID, RecurringSerieses.PayeeKey, RecurringSerieses.Currency,
		RecurringSerieses.Amount, RecurringSerieses.Frequency, RecurringSerieses.Pricing,
		RecurringSerieses.Status, RecurringSerieses.Origin, RecurringSerieses.LastSeen, RecurringSerieses.Occurrences, RecurringSerieses.PreviousAmount, RecurringSerieses.PriceChangedOn,
	)
}

func recurringListFilter(args RecurringListArgs) (golem.Predicate[RecurringSeries], error) {
	clauses := []golem.Predicate[RecurringSeries]{golem.All[RecurringSeries]()}
	if seriesID, chosen := args.SeriesID.Get(); chosen {
		clauses = append(clauses, RecurringSerieses.ID.Eq(seriesID))
	}
	payee, err := recurringListPayee(args)
	if err != nil {
		return golem.Predicate[RecurringSeries]{}, err
	}
	if payee != "" {
		clauses = append(clauses, RecurringSerieses.PayeeKey.Eq(payee))
	}
	return golem.And(clauses...), nil
}

func recurringListPayee(args RecurringListArgs) (string, error) {
	payee, chosen := args.PayeeKey.Get()
	if !chosen {
		return "", nil
	}
	return validatedPayeeKey(recurringListOperation, "payeeKey", payee)
}

func WatchOwnRecurringSeries(_ context.Context, actor Actor, args RecurringListArgs) (golem.Predicate[RecurringSeries], error) {
	filter, err := recurringListFilter(args)
	if err != nil {
		return golem.Predicate[RecurringSeries]{}, err
	}
	return RecurringSerieses.UserID.Eq(actor.UserID).And(filter), nil
}

func WatchOwnPayments(_ context.Context, actor Actor, args RecurringListArgs) (golem.Predicate[Event], error) {
	payee, err := recurringListPayee(args)
	if err != nil || payee == "" {
		return Events.UserID.Eq(actor.UserID), err
	}
	return Events.UserID.Eq(actor.UserID).And(Events.PayeeKey.Eq(payee)), nil
}

func WatchOwnCategories(_ context.Context, actor Actor, _ RecurringListArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchOwnPayeeIdentities(_ context.Context, actor Actor, _ RecurringListArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

func WatchLogoImages(context.Context, Actor, RecurringListArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
