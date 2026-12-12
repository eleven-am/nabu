package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

const eventRecordsRevision = "effective-date-id-asc-1"

type EventRecordsArgs struct {
	EventID golem.UUID `golem:"graphql=eventId"`
}

var recordsOldestFirst = rowKeyset[Record, golem.Date]{
	operation: "eventRecords",
	leading:   Records.EffectiveDate,
	id:        Records.ID,
	order:     Records.OrderBy(Records.EffectiveDate.Asc(), Records.ID.Asc()),
	text:      dateText,
}

func EventRecords(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[EventRecordsArgs]) (golem.PageBatch[golem.Row[Record]], error) {
	return recordsOldestFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[Record]) ([]golem.Row[Record], error) {
		return caller.Records.FindMany(ctx, append(options,
			Records.Where(Records.EventID.Eq(request.Arguments().EventID)),
			Records.Select(Records.ID, Records.AccountID, Records.EffectiveDate, Records.Amount, Records.Currency, Records.Direction, Records.RemittanceInformation),
		)...)
	})
}

func WatchOwnEventRecords(_ context.Context, actor Actor, args EventRecordsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID).And(Records.EventID.Eq(args.EventID)), nil
}

func WatchOwnEventRecordAccounts(_ context.Context, actor Actor, _ EventRecordsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

func WatchOwnEventRecordBankSessions(_ context.Context, actor Actor, _ EventRecordsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}
