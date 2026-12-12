package store

import (
	"context"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	transactionFeedDefaultTake   = 60
	transactionFeedMaxTake       = 100
	transactionFeedMaxCandidates = 400
	transactionFeedRevision      = "event-date-id-desc-1"
	maxNamedPayees               = 400

	feedUncategorised          = "none"
	feedOperation              = "transactionFeed"
	messageInvalidFeedCategory = "category must be a category id or none"
)

func TransactionFeed(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[TransactionFeedArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	var failed golem.PageBatch[golem.Row[Event]]
	filter, err := TransactionFeedFilter(ctx, caller, request.Arguments())
	if err != nil {
		return failed, err
	}
	take := int(request.Take())
	rows, next, err := TransactionFeedPage(ctx, caller, filter, request.State(), take)
	if err != nil {
		return failed, err
	}
	return golem.PageItems(rows, uint32(len(rows)), next), nil
}

func TransactionFeedPage(ctx context.Context, caller *Caller[Principal], filter golem.Predicate[Event], state []byte, take int) ([]golem.Row[Event], []byte, error) {
	resumeAfter, err := decodeFeedKeyset(state)
	if err != nil {
		return nil, nil, err
	}
	rows, err := feedRowsAfter(ctx, caller, filter, resumeAfter, take+1)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) <= take {
		return rows, nil, nil
	}
	page := rows[:take]
	last, err := feedKeysetOf(page[take-1])
	if err != nil {
		return nil, nil, err
	}
	next, err := last.encode()
	return page, next, err
}

func feedRowsAfter(ctx context.Context, caller *Caller[Principal], filter golem.Predicate[Event], after *feedKeyset, limit int) ([]golem.Row[Event], error) {
	if after == nil {
		return readFeedRows(ctx, caller, filter, limit)
	}
	boundary, err := readFeedRows(ctx, caller, golem.And(filter, after.sharesDate()), 0)
	if err != nil {
		return nil, err
	}
	rows := after.dropSeen(boundary)
	if len(rows) >= limit {
		return rows[:limit], nil
	}
	older, err := readFeedRows(ctx, caller, golem.And(filter, after.isBeforeDate()), limit-len(rows))
	if err != nil {
		return nil, err
	}
	return append(rows, older...), nil
}

func readFeedRows(ctx context.Context, caller *Caller[Principal], predicate golem.Predicate[Event], limit int) ([]golem.Row[Event], error) {
	options := []golem.ReadOption[Event]{
		Events.Where(predicate),
		Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		eventRowProjection(),
	}
	if limit > 0 {
		options = append(options, Events.Take(limit))
	}
	return caller.Events.FindMany(ctx, options...)
}

func TransactionFeedFilter(ctx context.Context, caller *Caller[Principal], args TransactionFeedArgs) (golem.Predicate[Event], error) {
	clauses := make([]golem.Predicate[Event], 0, 9)
	if event, ok := args.Event.Get(); ok {
		clauses = append(clauses, Events.ID.Eq(event))
	}
	account, byAccount := args.Account.Get()
	if byAccount {
		clauses = append(clauses, eventsOfAccount(account))
	}
	if direction, ok := args.Direction.Get(); ok {
		clauses = append(clauses, directionClause(direction, account, byAccount))
	}
	if from, ok := args.From.Get(); ok {
		clauses = append(clauses, Events.Date.GTE(from))
	}
	if to, ok := args.To.Get(); ok {
		clauses = append(clauses, Events.Date.LTE(to))
	}
	if least, ok := args.Min.Get(); ok {
		clauses = append(clauses, Events.Amount.GTE(least))
	}
	if most, ok := args.Max.Get(); ok {
		clauses = append(clauses, Events.Amount.LTE(most))
	}
	if text, ok := args.Text.Get(); ok && strings.TrimSpace(text) != "" {
		match, err := eventTextMatch(ctx, caller, strings.TrimSpace(text))
		if err != nil {
			return golem.Predicate[Event]{}, err
		}
		clauses = append(clauses, match)
	}
	category, err := feedCategoryClause(args.Category)
	if err != nil {
		return golem.Predicate[Event]{}, err
	}
	clauses = append(clauses, category...)
	if payee, ok := args.Payee.Get(); ok && strings.TrimSpace(payee) != "" {
		payeeKey, err := PayeeKeyNamed(ctx, caller, PayeeNamedArgs{Operation: feedOperation, Name: payee})
		if err != nil {
			return golem.Predicate[Event]{}, err
		}
		clauses = append(clauses, Events.PayeeKey.Eq(payeeKey))
	}
	return golem.And(clauses...), nil
}

func eventsOfAccount(account golem.UUID) golem.Predicate[Event] {
	return Events.Records.Some(Records.AccountID.Eq(account))
}

func directionClause(direction Direction, account golem.UUID, byAccount bool) golem.Predicate[Event] {
	if byAccount {
		return Events.Records.Some(golem.And(Records.AccountID.Eq(account), Records.Direction.Eq(direction)))
	}
	return golem.And(Events.Kind.Ne(EventMove), Events.Direction.Eq(direction))
}

func eventTextMatch(ctx context.Context, caller *Caller[Principal], text string) (golem.Predicate[Event], error) {
	insensitive := golem.ASCIIInsensitive()
	matches := []golem.Predicate[Event]{
		Events.Records.Some(golem.Or(
			Records.CreditorName.Compare(insensitive).Contains(text),
			Records.DebtorName.Compare(insensitive).Contains(text),
			Records.RemittanceInformation.Compare(insensitive).Contains(text),
		)),
	}
	if key := ledger.NameKey(text); key != "" {
		matches = append(matches, Events.PayeeKey.Contains(key))
	}
	named, err := payeeKeysNamed(ctx, caller, text)
	if err != nil {
		return golem.Predicate[Event]{}, err
	}
	if len(named) > 0 {
		matches = append(matches, Events.PayeeKey.In(named...))
	}
	return golem.Or(matches...), nil
}

func payeeKeysNamed(ctx context.Context, caller *Caller[Principal], text string) ([]string, error) {
	rows, err := caller.PayeeIdentities.FindMany(ctx,
		PayeeIdentities.Where(PayeeIdentities.DisplayName.Compare(golem.ASCIIInsensitive()).Contains(text)),
		PayeeIdentities.Take(maxNamedPayees),
		PayeeIdentities.Select(PayeeIdentities.PayeeKey))
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(rows))
	for i, row := range rows {
		if keys[i], err = bankingValue(row, PayeeIdentities.PayeeKey); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

func feedCategoryClause(category golem.InputValue[string]) ([]golem.Predicate[Event], error) {
	value, ok := category.Get()
	switch {
	case !ok:
		return nil, nil
	case value == feedUncategorised:
		return []golem.Predicate[Event]{Events.CategoryID.IsNull(), Events.Kind.Ne(EventMove)}, nil
	}
	id, err := golem.ParseUUID(value)
	if err != nil {
		return nil, golem.InputError(golem.ReasonInvalidValue, feedOperation, "category", messageInvalidFeedCategory, err)
	}
	return []golem.Predicate[Event]{Events.CategoryID.Eq(id)}, nil
}

func eventRowProjection() golem.Projection[Event] {
	return Events.Select(
		Events.ID, Events.UserID, Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction,
		Events.AccountID, Events.FaceRecordID, Events.CounterAccountID, Events.CounterLabel, Events.CounterAmount, Events.CounterCurrency,
		Events.PayeeKey, Events.RefundOfEventID, Events.CategoryID, Events.CategoryReason, Events.GroupedBy, Events.Doubt, Events.Status,
		Events.Description,
		Events.Category.Select(Categories.Name, Categories.Color, Categories.BuiltinKey),
		Events.Records.Count(),
	)
}

func WatchOwnFeedEvents(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedRecords(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedPayeeRules(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedCategories(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedSeries(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedPayeeIdentities(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

func WatchFeedLogoImages(context.Context, Actor, TransactionFeedArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

func WatchOwnFeedAccounts(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

func WatchOwnFeedBankSessions(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}
