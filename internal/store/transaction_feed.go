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

const maxMCPTransactionDays = 366

type mcpReadLimitsKey struct{}

// WithMCPReadLimits applies tool-specific resource limits to shared reads.
func WithMCPReadLimits(ctx context.Context) context.Context {
	return context.WithValue(ctx, mcpReadLimitsKey{}, true)
}

func limitMCPTransactionRange(ctx context.Context, args TransactionFeedArgs) error {
	if limited, _ := ctx.Value(mcpReadLimitsKey{}).(bool); !limited {
		return nil
	}
	from, hasFrom := args.From.Get()
	to, hasTo := args.To.Get()
	start, end := dayOf(from), dayOf(to)
	if !hasFrom || !hasTo || end.Before(start) || !end.Before(start.AddDate(0, 0, maxMCPTransactionDays)) {
		return golem.InputError(golem.ReasonInvalidValue, feedOperation, "to", "the date range must be ordered and cover at most 366 days", nil)
	}
	return nil
}

// TransactionFeed returns one page of the caller's events matching the filter
// arguments, newest first. It writes nothing. It returns the filter errors of
// TransactionFeedFilter and the cursor error of TransactionFeedPage.
func TransactionFeed(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[TransactionFeedArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	var failed golem.PageBatch[golem.Row[Event]]
	if err := limitMCPTransactionRange(ctx, request.Arguments()); err != nil {
		return failed, err
	}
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

// TransactionFeedPage reads up to take events matching the filter, newest day
// first and by ID within a day, continuing after the position in state (empty
// for the first page). It returns the rows and the cursor of the next page, nil
// when there is no more, and an invalid cursor refusal for state it did not
// issue.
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

// feedRowsAfter reads a bounded page in feed order, strictly after the saved position.
func feedRowsAfter(ctx context.Context, caller *Caller[Principal], filter golem.Predicate[Event], after *feedKeyset, limit int) ([]golem.Row[Event], error) {
	options := []golem.ReadOption[Event]{
		Events.Where(filter),
		Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		Events.Take(limit),
		eventRowProjection(),
	}
	if after != nil {
		options = append(options, golem.SeekAfter(
			golem.SeekValue(Events.Date, after.date),
			golem.SeekValue(Events.ID, after.id),
		))
	}
	return caller.Events.FindMany(ctx, options...)
}

// TransactionFeedFilter turns the feed arguments into one predicate: event,
// account, direction, day range, amount range, text search, category and payee,
// all of which must match. It refuses with an invalid value error for a category
// that is neither none nor an ID, and returns the failure of resolving a payee
// name.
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
		payeeKey, err := PayeeKeyNamed(ctx, caller, PayeeNamedArgs{Operation: feedOperation, Name: payee, Field: "payee"})
		if err != nil {
			return golem.Predicate[Event]{}, err
		}
		clauses = append(clauses, Events.PayeeKey.Eq(payeeKey))
	}
	return golem.And(clauses...), nil
}

// eventsOfAccount selects events with a record on the account.
func eventsOfAccount(account golem.UUID) golem.Predicate[Event] {
	return Events.Records.Some(Records.AccountID.Eq(account))
}

// directionClause selects by direction. For an account it matches records on that
// account in the direction; otherwise it matches events that are not moves.
func directionClause(direction Direction, account golem.UUID, byAccount bool) golem.Predicate[Event] {
	if byAccount {
		return Events.Records.Some(golem.And(Records.AccountID.Eq(account), Records.Direction.Eq(direction)))
	}
	return golem.And(Events.Kind.Ne(EventMove), Events.Direction.Eq(direction))
}

// eventTextMatch selects events whose records' names or remittance text contain
// the text without regard to case, whose payee key contains the text's key, or
// whose payee has a display name containing it.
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

// payeeKeysNamed returns the keys of up to 400 payees whose display name contains
// the text without regard to case.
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
		if keys[i], err = selectedValue(row, PayeeIdentities.PayeeKey); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// feedCategoryClause turns the category argument into clauses: none for no
// filter, uncategorised events that are not moves for "none", or the category by
// ID. A malformed ID is an invalid value error.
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

// eventRowProjection selects the event columns the feed shows, with the category
// and the number of records.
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

// WatchOwnFeedEvents selects the actor's events, whose change invalidates the
// transaction feed.
func WatchOwnFeedEvents(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedRecords selects the actor's records, whose change invalidates the
// transaction feed.
func WatchOwnFeedRecords(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedPayeeRules selects the actor's payee rules, whose change
// invalidates the transaction feed.
func WatchOwnFeedPayeeRules(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedCategories selects the actor's categories, whose change invalidates
// the transaction feed.
func WatchOwnFeedCategories(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedSeries selects the actor's recurring series, whose change
// invalidates the transaction feed.
func WatchOwnFeedSeries(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedPayeeIdentities selects the actor's payee identities, whose change
// invalidates the transaction feed.
func WatchOwnFeedPayeeIdentities(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchFeedLogoImages selects every logo image, whose change invalidates the
// transaction feed. Logos are shared by all users.
func WatchFeedLogoImages(context.Context, Actor, TransactionFeedArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

// WatchOwnFeedAccounts selects the actor's accounts, whose change invalidates the
// transaction feed.
func WatchOwnFeedAccounts(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnFeedBankSessions selects the actor's bank sessions, whose change
// invalidates the transaction feed.
func WatchOwnFeedBankSessions(_ context.Context, actor Actor, _ TransactionFeedArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}
