package store

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

const (
	balancePageSize   = 500
	attentionRevision = "urgency-when-subject-1"
)

var attentionUrgency = map[AttentionKind]int{
	AttentionConsentExpired:   0,
	AttentionConsentRevoked:   0,
	AttentionSyncFailed:       1,
	AttentionConsentExpiring:  2,
	AttentionSyncPartial:      3,
	AttentionCurrencyUnusable: 4,
	AttentionBalanceGap:       5,
}

type attentionPlace struct {
	Urgency int
	When    int64
	Subject string
}

func compareAttentionPlaces(a, b attentionPlace) int {
	return cmp.Or(cmp.Compare(a.Urgency, b.Urgency), cmp.Compare(a.When, b.When), strings.Compare(a.Subject, b.Subject))
}

type placedAttention struct {
	item  AttentionItem
	place attentionPlace
}

var attentionInPlace = sliceKeyset[placedAttention, attentionPlace]{
	operation: "attention",
	keyOf:     func(placed placedAttention) attentionPlace { return placed.place },
	compare:   compareAttentionPlaces,
}

// Attention pages through everything that needs the calling user's attention: bank
// consents that expired, were revoked or are about to expire, failed or partial syncs,
// accounts in an unusable currency and gaps in an account's balances. Items are ordered
// by urgency, then the most recent first, then subject, and paged by keyset over request.
// It returns ErrDependenciesNotInstalled before the store is set up. It only reads,
// through the Principal caller.
func Attention(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[AttentionArgs]) (golem.PageBatch[AttentionItem], error) {
	var failed golem.PageBatch[AttentionItem]
	placed, err := everyAttentionItem(ctx, caller)
	if err != nil {
		return failed, err
	}
	page, err := attentionInPlace.page(placed, request.State(), int(request.Take()))
	if err != nil {
		return failed, err
	}
	items := make([]AttentionItem, len(page.items))
	for i, entry := range page.items {
		items[i] = entry.item
	}
	return pageItemsOf(page, items), nil
}

func everyAttentionItem(ctx context.Context, caller *Caller[Principal]) ([]placedAttention, error) {
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	now := deps.Now()
	items, err := consentAttention(ctx, caller, now, deps.Policy.ConsentWarnWindow)
	if err != nil {
		return nil, err
	}
	syncItems, err := syncAttention(ctx, caller)
	if err != nil {
		return nil, err
	}
	accounts, err := ownAccounts(ctx, caller)
	if err != nil {
		return nil, err
	}
	currencyItems := currencyAttention(accounts)
	gapItems, err := balanceGapAttention(ctx, caller, accounts, deps.ViewerNow(ctx))
	if err != nil {
		return nil, err
	}
	items = append(append(append(items, syncItems...), currencyItems...), gapItems...)
	placed := make([]placedAttention, len(items))
	for i, item := range items {
		place, err := attentionPlaceOf(item)
		if err != nil {
			return nil, err
		}
		placed[i] = placedAttention{item: item, place: place}
	}
	slices.SortFunc(placed, func(a, b placedAttention) int { return compareAttentionPlaces(a.place, b.place) })
	return placed, nil
}

func attentionPlaceOf(item AttentionItem) (attentionPlace, error) {
	subject, err := attentionSubjectOf(item)
	if err != nil {
		return attentionPlace{}, err
	}
	when := -item.At.UnixNano()
	if item.Kind == AttentionConsentExpiring {
		when = item.At.UnixNano()
	}
	return attentionPlace{Urgency: attentionUrgency[item.Kind], When: when, Subject: subject.String()}, nil
}

func attentionSubjectOf(item AttentionItem) (golem.UUID, error) {
	switch {
	case item.BankSession != nil:
		return selectedValue(*item.BankSession, BankSessions.ID)
	case item.Account != nil:
		return selectedValue(*item.Account, Accounts.ID)
	case item.SyncRun != nil:
		return selectedValue(*item.SyncRun, SyncRuns.ID)
	}
	return golem.UUID{}, errIncompleteRow
}

func consentAttention(ctx context.Context, caller *Caller[Principal], now time.Time, warnWindow time.Duration) ([]AttentionItem, error) {
	rows, err := caller.BankSessions.FindMany(ctx,
		BankSessions.Where(golem.All[BankSession]()),
		BankSessions.OrderBy(BankSessions.ID.Asc()),
		BankSessions.Select(bankConnectionColumns()...),
	)
	if err != nil {
		return nil, err
	}
	connections, err := bankConnectionsOf(rows)
	if err != nil {
		return nil, err
	}
	currents := currentOfEachBank(connections, now)
	items := make([]AttentionItem, 0, len(rows))
	for i, connection := range connections {
		if !currents.isCurrent(connection.id) {
			continue
		}
		switch connection.stateAt(now, warnWindow) {
		case ConnectionExpiring:
			items = append(items, AttentionItem{Kind: AttentionConsentExpiring, BankSession: &rows[i], At: connection.validUntil})
		case ConnectionExpired:
			items = append(items, AttentionItem{Kind: AttentionConsentExpired, BankSession: &rows[i], At: connection.validUntil})
		case ConnectionRevoked:
			if connection.status == SessionRevoked {
				items = append(items, AttentionItem{Kind: AttentionConsentRevoked, BankSession: &rows[i], At: connection.validUntil})
			}
		}
	}
	return items, nil
}

func syncAttention(ctx context.Context, caller *Caller[Principal]) ([]AttentionItem, error) {
	row, found, err := caller.SyncRuns.FindFirst(ctx,
		SyncRuns.Where(SyncRuns.FinishedAt.IsNotNull()),
		SyncRuns.OrderBy(SyncRuns.FinishedAt.Desc()),
		SyncRuns.Select(SyncRuns.ID, SyncRuns.Status, SyncRuns.FinishedAt),
	)
	if err != nil || !found {
		return nil, err
	}
	status, statusOK := golem.Value(row, SyncRuns.Status).Get()
	finishedAt, finishedOK := golem.Value(row, SyncRuns.FinishedAt).Get()
	if !statusOK || !finishedOK {
		return nil, errIncompleteRow
	}
	switch status {
	case SyncFailed:
		return []AttentionItem{{Kind: AttentionSyncFailed, SyncRun: &row, At: finishedAt}}, nil
	case SyncPartial:
		return []AttentionItem{{Kind: AttentionSyncPartial, SyncRun: &row, At: finishedAt}}, nil
	default:
		return nil, nil
	}
}

func currencyAttention(accounts []ownAccount) []AttentionItem {
	var items []AttentionItem
	for _, account := range accounts {
		if !banking.IsUsableCurrency(account.currency) {
			items = append(items, AttentionItem{Kind: AttentionCurrencyUnusable, Account: &account.row, At: account.updatedAt})
		}
	}
	return items
}

func balanceGapAttention(ctx context.Context, caller *Caller[Principal], allAccounts []ownAccount, localNow time.Time) ([]AttentionItem, error) {
	accounts := slices.DeleteFunc(slices.Clone(allAccounts), func(account ownAccount) bool { return !banking.IsUsableCurrency(account.currency) })
	since, err := golem.DateFromTime(localNow.AddDate(0, 0, 1-balanceHistoryDays))
	if err != nil {
		return nil, err
	}
	days, err := reconcilableBalancesOf(ctx, caller.Balances, accounts)
	if err != nil {
		return nil, err
	}
	lines, err := bookedAccountLinesOf(ctx, caller, accounts, allTime)
	if err != nil {
		return nil, err
	}
	var items []AttentionItem
	for _, account := range accounts {
		if len(days[account.id]) == 0 {
			continue
		}
		gaps, err := banking.ReconcileBalances(days[account.id], movementsOf(lines[account.id]))
		if err != nil {
			return nil, err
		}
		gaps = slices.DeleteFunc(gaps, func(gap banking.BalanceGap) bool { return gap.From.String() < since.String() })
		if len(gaps) == 0 {
			continue
		}
		latest := gaps[len(gaps)-1]
		items = append(items, AttentionItem{
			Kind:    AttentionBalanceGap,
			Account: &account.row,
			Gap:     &BalanceGapNotice{From: latest.From, Amount: latest.Unexplained, Currency: account.currency, Others: int32(len(gaps) - 1)},
			At:      time.Date(latest.From.Year(), latest.From.Month(), latest.From.Day(), 0, 0, 0, 0, time.UTC),
		})
	}
	return items, nil
}

func reconcilableBalancesOf(ctx context.Context, balances balanceReader, accounts []ownAccount) (map[golem.UUID][]banking.DailyBalance, error) {
	if len(accounts) == 0 {
		return nil, nil
	}
	accountIDs := make([]golem.UUID, len(accounts))
	for i, account := range accounts {
		accountIDs[i] = account.id
	}
	rows, err := allBalancesOf(ctx, balances, accountIDs)
	if err != nil {
		return nil, err
	}
	byAccount, err := balanceValuesByAccount(rows)
	if err != nil {
		return nil, err
	}
	days := make(map[golem.UUID][]banking.DailyBalance, len(accounts))
	for _, account := range accounts {
		days[account.id] = dailyBalancesOf(balanceValuesForCurrency(byAccount[account.id], account.currency))
	}
	return days, nil
}

func allBalancesOf(ctx context.Context, balances balanceReader, accountIDs []golem.UUID) ([]golem.Row[Balance], error) {
	return readAllPages(
		balancePageSize,
		func(after []golem.ReadOption[Balance]) ([]golem.Row[Balance], error) {
			return balances.FindMany(ctx, append([]golem.ReadOption[Balance]{
				Balances.Where(golem.And(
					Balances.AccountID.In(accountIDs...),
					Balances.BalanceType.Compare(golem.DefaultComparison()).In(banking.BalanceTypesByPreference()...),
				)),
				Balances.OrderBy(Balances.ID.Asc()),
				Balances.Take(balancePageSize),
				Balances.Select(Balances.ID, Balances.AccountID, Balances.BalanceType, Balances.AsOf, Balances.Amount, Balances.Currency),
			}, after...)...)
		},
		func(row golem.Row[Balance]) (golem.UUID, error) {
			id, ok := golem.Value(row, Balances.ID).Get()
			if !ok {
				return golem.UUID{}, errIncompleteRow
			}
			return id, nil
		},
		Balances.ByID.Value,
	)
}

func dailyBalancesOf(byID map[golem.UUID]balanceValue) []banking.DailyBalance {
	var reconcilable []banking.BalanceCandidate
	for _, candidate := range candidatesOf(byID) {
		if banking.ReconcilableBalanceType(candidate.Type) {
			reconcilable = append(reconcilable, candidate)
		}
	}
	preferred := banking.PreferredBalancePerDay(reconcilable)
	days := make([]banking.DailyBalance, len(preferred))
	for i, candidate := range preferred {
		days[i] = banking.DailyBalance{Date: candidate.AsOf, Amount: byID[candidate.ID].value.amount}
	}
	return days
}

type accountMovement struct {
	accountID golem.UUID
	eventID   golem.UUID
	currency  string
	movement  banking.BookedMovement
}

type movementPeriod struct {
	lines golem.Predicate[Record]
	moves golem.Predicate[Event]
}

var allTime = movementPeriod{lines: golem.All[Record](), moves: golem.All[Event]()}

func movementsBetween(from, to golem.Date) movementPeriod {
	return movementPeriod{
		lines: golem.And(Records.EffectiveDate.GTE(from), Records.EffectiveDate.LTE(to)),
		moves: golem.And(Events.Date.GTE(from), Events.Date.LTE(to)),
	}
}

func movementsOf(lines []accountMovement) []banking.BookedMovement {
	movements := make([]banking.BookedMovement, len(lines))
	for i, line := range lines {
		movements[i] = line.movement
	}
	return movements
}

func bookedAccountLinesOf(ctx context.Context, caller *Caller[Principal], accounts []ownAccount, period movementPeriod) (map[golem.UUID][]accountMovement, error) {
	if len(accounts) == 0 {
		return nil, nil
	}
	accountIDs := make([]golem.UUID, len(accounts))
	currencies := make(map[golem.UUID]string, len(accounts))
	for i, account := range accounts {
		accountIDs[i] = account.id
		currencies[account.id] = account.currency
	}
	ownLines, err := bookedLineMovementsOf(ctx, caller, accountIDs, period.lines)
	if err != nil {
		return nil, err
	}
	missingSides, err := missingMoveSidesOf(ctx, caller, accountIDs, period.moves)
	if err != nil {
		return nil, err
	}
	lines := make(map[golem.UUID][]accountMovement, len(accounts))
	for _, line := range append(ownLines, missingSides...) {
		if line.currency == currencies[line.accountID] {
			lines[line.accountID] = append(lines[line.accountID], line)
		}
	}
	return lines, nil
}

func bookedLineMovementsOf(ctx context.Context, caller *Caller[Principal], accountIDs []golem.UUID, within golem.Predicate[Record]) ([]accountMovement, error) {
	rows, err := readAllPages(
		ledgerPageSize,
		func(after []golem.ReadOption[Record]) ([]golem.Row[Record], error) {
			return caller.Records.FindMany(ctx, append([]golem.ReadOption[Record]{
				Records.Where(golem.And(
					Records.AccountID.In(accountIDs...),
					Records.Status.Eq(RecordBooked),
					Records.EventID.IsNotNull(),
					within,
				)),
				Records.OrderBy(Records.ID.Asc()),
				Records.Take(ledgerPageSize),
				Records.Select(Records.ID, Records.AccountID, Records.EventID, Records.Direction, Records.Amount, Records.Currency, Records.EffectiveDate),
			}, after...)...)
		},
		func(row golem.Row[Record]) (golem.UUID, error) { return selectedValue(row, Records.ID) },
		Records.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	lines := make([]accountMovement, len(rows))
	for i, row := range rows {
		accountID, accountOK := golem.Value(row, Records.AccountID).Get()
		eventID, eventOK := golem.Value(row, Records.EventID).Get()
		direction, directionOK := golem.Value(row, Records.Direction).Get()
		amount, amountOK := golem.Value(row, Records.Amount).Get()
		currency, currencyOK := golem.Value(row, Records.Currency).Get()
		bookedOn, dateOK := golem.Value(row, Records.EffectiveDate).Get()
		if !accountOK || !eventOK || !directionOK || !amountOK || !currencyOK || !dateOK {
			return nil, errIncompleteRow
		}
		lines[i] = accountMovement{accountID: accountID, eventID: eventID, currency: currency,
			movement: banking.BookedMovement{Date: bookedOn, Direction: banking.Direction(direction), Amount: amount}}
	}
	return lines, nil
}

func missingMoveSidesOf(ctx context.Context, caller *Caller[Principal], accountIDs []golem.UUID, within golem.Predicate[Event]) ([]accountMovement, error) {
	moves, err := readAllPages(
		ledgerPageSize,
		func(after []golem.ReadOption[Event]) ([]golem.Row[Event], error) {
			return caller.Events.FindMany(ctx, append([]golem.ReadOption[Event]{
				Events.Where(golem.And(
					Events.Kind.Eq(EventMove),
					Events.Status.Eq(RecordBooked),
					Events.CounterAccountID.In(accountIDs...),
					within,
				)),
				Events.OrderBy(Events.ID.Asc()),
				Events.Take(ledgerPageSize),
				Events.Select(Events.ID, Events.CounterAccountID, Events.Direction, Events.Amount, Events.Currency, Events.Date),
			}, after...)...)
		},
		func(row golem.Row[Event]) (golem.UUID, error) { return selectedValue(row, Events.ID) },
		Events.ByID.Value,
	)
	if err != nil {
		return nil, err
	}
	present, err := movesSeenOnTheirCounterAccount(ctx, caller, moves)
	if err != nil {
		return nil, err
	}
	var sides []accountMovement
	for _, row := range moves {
		id, idOK := golem.Value(row, Events.ID).Get()
		counterAccountID, counterOK := golem.Value(row, Events.CounterAccountID).Get()
		direction, directionOK := golem.Value(row, Events.Direction).Get()
		amount, amountOK := golem.Value(row, Events.Amount).Get()
		currency, currencyOK := golem.Value(row, Events.Currency).Get()
		movedOn, dateOK := golem.Value(row, Events.Date).Get()
		if !idOK || !counterOK || !directionOK || !amountOK || !currencyOK || !dateOK {
			return nil, errIncompleteRow
		}
		if present[id] {
			continue
		}
		sides = append(sides, accountMovement{accountID: counterAccountID, eventID: id, currency: currency,
			movement: banking.BookedMovement{Date: movedOn, Direction: banking.Direction(direction.opposite()), Amount: amount}})
	}
	return sides, nil
}

func movesSeenOnTheirCounterAccount(ctx context.Context, caller *Caller[Principal], moves []golem.Row[Event]) (map[golem.UUID]bool, error) {
	counterAccounts := make(map[golem.UUID]golem.UUID, len(moves))
	for _, row := range moves {
		id, idOK := golem.Value(row, Events.ID).Get()
		counterAccountID, counterOK := golem.Value(row, Events.CounterAccountID).Get()
		if !idOK || !counterOK {
			return nil, errIncompleteRow
		}
		counterAccounts[id] = counterAccountID
	}
	present := make(map[golem.UUID]bool)
	for batch := range slices.Chunk(slices.Collect(maps.Keys(counterAccounts)), ledgerPageSize) {
		rows, err := caller.Records.FindMany(ctx,
			Records.Where(Records.EventID.In(batch...)),
			Records.Select(Records.EventID, Records.AccountID))
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			eventID, eventOK := golem.Value(row, Records.EventID).Get()
			accountID, accountOK := golem.Value(row, Records.AccountID).Get()
			if !eventOK || !accountOK {
				return nil, errIncompleteRow
			}
			if counterAccounts[eventID] == accountID {
				present[eventID] = true
			}
		}
	}
	return present, nil
}

// WatchOwnAttentionSessions is the live-query scope for Attention's bank sessions: all of
// the actor's sessions. It never fails.
func WatchOwnAttentionSessions(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// WatchOwnAttentionSyncRuns is the live-query scope for Attention's sync runs: all of the
// actor's sync runs. It never fails.
func WatchOwnAttentionSyncRuns(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[SyncRun], error) {
	return SyncRuns.UserID.Eq(actor.UserID), nil
}

// WatchOwnAttentionAccounts is the live-query scope for Attention's accounts: all of the
// actor's accounts. It never fails.
func WatchOwnAttentionAccounts(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnAttentionBalances is the live-query scope for Attention's balances: all of the
// actor's balances. It never fails.
func WatchOwnAttentionBalances(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[Balance], error) {
	return Balances.UserID.Eq(actor.UserID), nil
}

// WatchOwnAttentionRecords is the live-query scope for Attention's records: all of the
// actor's records. It never fails.
func WatchOwnAttentionRecords(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnAttentionEvents is the live-query scope for Attention's events: all of the
// actor's events. It never fails.
func WatchOwnAttentionEvents(_ context.Context, actor Actor, _ AttentionArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}
