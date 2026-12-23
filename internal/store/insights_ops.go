package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	reasonInvalidPeriod     golem.Reason = "INVALID_PERIOD"
	monthlySummaryOperation              = "monthlySummary"
	monthlyHistoryOperation              = "monthlyHistory"
)

const (
	messageInvalidPeriod = "year and month must name a real calendar month"
	messageInvalidMonths = "months must be between 1 and 24"

	defaultHistoryMonths = 12
	maxHistoryMonths     = 24
)

var errIncompleteSummaryGroup = errors.New("summary group is missing a dimension or measure")

type calendarMonth struct {
	first golem.Date
	next  golem.Date
}

func MonthlySummary(ctx context.Context, caller *Caller[Principal], args MonthlySummaryArgs) (MonthlySummaryResult, error) {
	month, err := calendarMonthOf(args)
	if err != nil {
		return MonthlySummaryResult{}, err
	}
	totals, err := monthlyTotalsOf(ctx, caller, monthlySummaryOperation, []calendarMonth{month})
	if err != nil {
		return MonthlySummaryResult{}, err
	}
	categories, err := categorySpendingIn(ctx, caller, month)
	if err != nil {
		return MonthlySummaryResult{}, err
	}
	return MonthlySummaryResult{Year: totals[0].Year, Month: totals[0].Month, Entries: totals[0].Entries, Categories: categories}, nil
}

func MonthlyHistory(ctx context.Context, caller *Caller[Principal], args MonthlyHistoryArgs) ([]MonthlyTotalsResult, error) {
	count, err := historyMonths(args)
	if err != nil {
		return nil, err
	}
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	months, err := monthsEndingAt(deps.ViewerNow(ctx), count)
	if err != nil {
		return nil, err
	}
	return monthlyTotalsOf(ctx, caller, monthlyHistoryOperation, months)
}

func ViewActivityStart(ctx context.Context, caller *Caller[Principal], _ ActivityStartArgs) (ActivityStart, error) {
	earliest, found, err := caller.Events.FindFirst(ctx,
		Events.Where(golem.Or(countedIncome(), countedPurchases(), countedRefunds())),
		Events.OrderBy(Events.Date.Asc()),
		Events.Select(Events.Date),
	)
	if err != nil || !found {
		return ActivityStart{}, err
	}
	date, ok := golem.Value(earliest, Events.Date).Get()
	if !ok {
		return ActivityStart{}, errIncompleteRow
	}
	month, err := golem.NewDate(date.Year(), date.Month(), 1)
	if err != nil {
		return ActivityStart{}, err
	}
	return ActivityStart{Month: &month}, nil
}

func historyMonths(args MonthlyHistoryArgs) (int, error) {
	months, requested := args.Months.Get()
	if !requested {
		return defaultHistoryMonths, nil
	}
	if months < 1 || months > maxHistoryMonths {
		return 0, golem.InputError(reasonInvalidPeriod, monthlyHistoryOperation, "months", messageInvalidMonths, nil)
	}
	return int(months), nil
}

func monthsEndingAt(now time.Time, count int) ([]calendarMonth, error) {
	months := make([]calendarMonth, 0, count)
	for back := range count {
		start := time.Date(now.Year(), now.Month()-time.Month(back), 1, 0, 0, 0, 0, time.UTC)
		month, err := calendarMonthStartingAt(start)
		if err != nil {
			return nil, err
		}
		months = append(months, month)
	}
	return months, nil
}

func calendarMonthStartingAt(start time.Time) (calendarMonth, error) {
	first, err := golem.DateFromTime(start)
	if err != nil {
		return calendarMonth{}, err
	}
	next, err := golem.DateFromTime(start.AddDate(0, 1, 0))
	if err != nil {
		return calendarMonth{}, err
	}
	return calendarMonth{first: first, next: next}, nil
}

func monthlyTotalsOf(ctx context.Context, caller *Caller[Principal], operation string, months []calendarMonth) ([]MonthlyTotalsResult, error) {
	span := spanOf(months)
	byMonth := flowShape{operation: operation, by: FlowBucketMonth, groups: len(months) * maxFlowGroups}
	received, err := incomeSums(ctx, caller, span, byMonth)
	if err != nil {
		return nil, err
	}
	spent, err := spendingSums(ctx, caller, span, byMonth)
	if err != nil {
		return nil, err
	}
	totals := make([]MonthlyTotalsResult, len(months))
	for i, month := range months {
		totals[i] = MonthlyTotalsResult{
			Year:    int32(month.first.Year()),
			Month:   int32(month.first.Month()),
			Entries: summaryEntriesOf(slices.Concat(sumsIn(received, month), sumsIn(spent, month))),
		}
	}
	return totals, nil
}

func categorySpendingIn(ctx context.Context, caller *Caller[Principal], month calendarMonth) ([]CategoryTotal, error) {
	byCategory := flowShape{operation: monthlySummaryOperation, by: FlowBucketMonth, byCategory: true, groups: maxFlowGroups}
	spent, err := spendingSums(ctx, caller, spanOf([]calendarMonth{month}), byCategory)
	if err != nil {
		return nil, err
	}
	categories, err := categoryRowsOf(ctx, caller, spent)
	if err != nil {
		return nil, err
	}
	return categoryTotalsOf(sumsIn(spent, month), categories)
}

func spanOf(months []calendarMonth) golem.Predicate[Event] {
	earliest, latest := months[0], months[0]
	for _, month := range months[1:] {
		if month.index() < earliest.index() {
			earliest = month
		}
		if month.index() > latest.index() {
			latest = month
		}
	}
	return golem.And(Events.Date.GTE(earliest.first), Events.Date.LT(latest.next))
}

func (month calendarMonth) index() int {
	return month.first.Year()*12 + int(month.first.Month())
}

func sumsIn(sums []flowSum, month calendarMonth) []flowSum {
	var inMonth []flowSum
	for _, sum := range sums {
		if sum.key.bucketed && sum.key.bucket == month.first {
			inMonth = append(inMonth, sum)
		}
	}
	return inMonth
}

func calendarMonthOf(args MonthlySummaryArgs) (calendarMonth, error) {
	first, err := golem.NewDate(int(args.Year), time.Month(args.Month), 1)
	if err != nil {
		return calendarMonth{}, invalidPeriod(err)
	}
	next, err := golem.DateFromTime(time.Date(first.Year(), first.Month()+1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return calendarMonth{}, invalidPeriod(err)
	}
	return calendarMonth{first: first, next: next}, nil
}

func invalidPeriod(cause error) error {
	return golem.InputError(reasonInvalidPeriod, monthlySummaryOperation, "month", messageInvalidPeriod, cause)
}

func summaryEntriesOf(sums []flowSum) []MonthlySummaryEntry {
	entries := make([]MonthlySummaryEntry, len(sums))
	for i, sum := range sums {
		entries[i] = MonthlySummaryEntry{Direction: sum.direction, Currency: sum.key.currency, Total: sum.total, Count: sum.count}
	}
	return entries
}

func categoryTotalsOf(sums []flowSum, categories map[golem.UUID]golem.Row[Category]) ([]CategoryTotal, error) {
	totals := make([]CategoryTotal, 0, len(sums))
	for _, sum := range sums {
		total, err := categoryTotalOf(sum, categories)
		if err != nil {
			return nil, err
		}
		totals = append(totals, total)
	}
	return totals, nil
}

func categoryRowsOf(ctx context.Context, caller *Caller[Principal], sums []flowSum) (map[golem.UUID]golem.Row[Category], error) {
	var ids []golem.UUID
	for _, sum := range sums {
		if sum.key.categorised {
			ids = append(ids, sum.key.category)
		}
	}
	rows := make(map[golem.UUID]golem.Row[Category], len(ids))
	if len(ids) == 0 {
		return rows, nil
	}
	found, err := caller.Categories.FindMany(ctx,
		Categories.Where(Categories.ID.In(ids...)),
		Categories.Take(len(ids)),
		Categories.Select(Categories.ID),
	)
	if err != nil {
		return nil, err
	}
	for _, row := range found {
		id, ok := golem.Value(row, Categories.ID).Get()
		if !ok {
			return nil, errIncompleteRow
		}
		rows[id] = row
	}
	return rows, nil
}

func categoryTotalOf(sum flowSum, categories map[golem.UUID]golem.Row[Category]) (CategoryTotal, error) {
	total := CategoryTotal{Currency: sum.key.currency, Total: sum.total, Count: sum.count}
	if !sum.key.categorised {
		return total, nil
	}
	row, found := categories[sum.key.category]
	if !found {
		return CategoryTotal{}, fmt.Errorf("category %s of an event group is not readable", sum.key.category)
	}
	total.Category = &row
	return total, nil
}

func LoadAccountBalanceHistories(ctx context.Context, accountIDs []golem.UUID, _ AccountBalanceArgs) (map[golem.UUID][]golem.Row[Balance], error) {
	histories := make(map[golem.UUID][]golem.Row[Balance], len(accountIDs))
	for _, accountID := range accountIDs {
		histories[accountID] = nil
	}
	if len(accountIDs) == 0 {
		return histories, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	accountsByOwner, err := balanceAccountsByOwner(ctx, system.Accounts, accountIDs)
	if err != nil {
		return nil, err
	}
	for ownerID, ownedIDs := range accountsByOwner {
		ownerHistories, err := balanceHistoriesOf(ctx, system.Balances, ownerID, ownedIDs, deps.ViewerNow(ctx))
		if err != nil {
			return nil, err
		}
		for accountID, history := range ownerHistories {
			histories[accountID] = history
		}
	}
	return histories, nil
}

func LoadAccountBalanceIsFiller(ctx context.Context, accountIDs []golem.UUID, _ AccountBalanceArgs) (map[golem.UUID]bool, error) {
	filler := make(map[golem.UUID]bool, len(accountIDs))
	for _, accountID := range accountIDs {
		filler[accountID] = false
	}
	if len(accountIDs) == 0 {
		return filler, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	accountsByOwner, err := balanceAccountsByOwner(ctx, system.Accounts, accountIDs)
	if err != nil {
		return nil, err
	}
	for ownerID, ownedAccounts := range accountsByOwner {
		ownerFiller, err := fillerOnlyAccounts(ctx, system.Balances, Balances.UserID.Eq(ownerID), ownedAccounts)
		if err != nil {
			return nil, err
		}
		for accountID, onlyFiller := range ownerFiller {
			filler[accountID] = onlyFiller
		}
	}
	return filler, nil
}

func LoadAccountBalanceTraces(ctx context.Context, accountIDs []golem.UUID, args AccountBalanceArgs) (map[golem.UUID][]golem.Row[Balance], error) {
	histories, err := LoadAccountBalanceHistories(ctx, accountIDs, args)
	if err != nil {
		return nil, err
	}
	traces := make(map[golem.UUID][]golem.Row[Balance], len(histories))
	for accountID, history := range histories {
		traces[accountID] = traceOf(history, balanceTracePoints)
	}
	return traces, nil
}

func traceOf(history []golem.Row[Balance], points int) []golem.Row[Balance] {
	if len(history) <= points {
		return history
	}
	trace := make([]golem.Row[Balance], points)
	for i := range points {
		trace[i] = history[i*(len(history)-1)/(points-1)]
	}
	return trace
}

func WatchOwnMonthEvents(_ context.Context, actor Actor, _ MonthlySummaryArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnMonthCategories(_ context.Context, actor Actor, _ MonthlySummaryArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchOwnActivityEvents(_ context.Context, actor Actor, _ ActivityStartArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnHistoryEvents(_ context.Context, actor Actor, _ MonthlyHistoryArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}
