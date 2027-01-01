package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

const (
	maxPayeeCurrencies     = 10
	groupPageSize          = 500
	similarPayeesOperation = "similarPayees"
	payeeRankRevision      = "payment-count-desc-key-asc-1"
	keylessPayee           = ""
	otherPaymentsName      = "Other payments"
)

type payeeRank struct {
	Keyless  bool
	Payments int64
	PayeeKey string
}

func comparePayeeRanks(a, b payeeRank) int {
	if a.Keyless != b.Keyless {
		return boolOrder(a.Keyless) - boolOrder(b.Keyless)
	}
	return cmp.Or(cmp.Compare(b.Payments, a.Payments), strings.Compare(a.PayeeKey, b.PayeeKey))
}

func boolOrder(value bool) int {
	if value {
		return 1
	}
	return 0
}

func mostPaidFirst(operation string) sliceKeyset[payeeRank, payeeRank] {
	return sliceKeyset[payeeRank, payeeRank]{operation: operation, keyOf: func(rank payeeRank) payeeRank { return rank }, compare: comparePayeeRanks}
}

// UncategorisedPayees pages through the calling user's payees that have counted purchases
// without a category, most paid first (payee key as tie-break, purchases without a payee
// last as "Other payments"), using keyset paging over request. Each entry carries its
// payment count, per-currency totals, last booked date, name and logo. It only reads,
// through the Principal caller, and returns ErrSystemNotBound when no system is bound.
func UncategorisedPayees(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[UncategorisedPayeesArgs]) (golem.PageBatch[UncategorisedPayee], error) {
	var failed golem.PageBatch[UncategorisedPayee]
	ranks, err := uncategorisedRanks(ctx, caller)
	if err != nil {
		return failed, err
	}
	page, err := mostPaidFirst("uncategorisedPayees").page(ranks, request.State(), int(request.Take()))
	if err != nil {
		return failed, err
	}
	payees, err := uncategorisedPayeesRanked(ctx, caller, page.items)
	if err != nil {
		return failed, err
	}
	return pageItemsOf(page, payees), nil
}

func uncategorisedPayeesRanked(ctx context.Context, caller *Caller[Principal], ranks []payeeRank) ([]UncategorisedPayee, error) {
	listed := make([]string, len(ranks))
	var payeeKeys []string
	for i, rank := range ranks {
		listed[i] = rank.PayeeKey
		if !rank.Keyless {
			payeeKeys = append(payeeKeys, rank.PayeeKey)
		}
	}
	if len(listed) == 0 {
		return []UncategorisedPayee{}, nil
	}
	groups, err := allGroups(ctx, caller.Events, uncategorisedCurrencyGroups(listed)...)
	if err != nil {
		return nil, err
	}
	payees, err := uncategorisedPayeesOf(listed, groups)
	if err != nil {
		return nil, err
	}
	looks, err := payeeLooksByKey(ctx, golem.ActorFrom[Actor](ctx).UserID, payeeKeys)
	if err != nil {
		return nil, err
	}
	for i := range payees {
		if payees[i].PayeeKey == nil {
			payees[i].Name = otherPaymentsName
			continue
		}
		look := looks[*payees[i].PayeeKey]
		payees[i].Name, payees[i].Logo = look.name, look.logo
	}
	return payees, nil
}

func uncategorisedPurchases() golem.Predicate[Event] {
	return golem.And(countedPurchases(), Events.CategoryID.IsNull())
}

func uncategorisedRanks(ctx context.Context, caller *Caller[Principal]) ([]payeeRank, error) {
	payeeKey := Events.PayeeKey.Dimension()
	payments := Events.CountAll()
	groups, err := allGroups(ctx, caller.Events,
		Events.GroupWhere(uncategorisedPurchases()),
		Events.GroupDimensions(payeeKey),
		Events.GroupMeasures(payments),
		Events.GroupOrderBy(payeeKey.Asc()),
	)
	if err != nil {
		return nil, err
	}
	ranks := make([]payeeRank, len(groups))
	for i, group := range groups {
		key, hasKey := golem.GroupValue(group, payeeKey).Get()
		count, hasCount := golem.GroupValue(group, payments).Get()
		if !hasKey || !hasCount {
			return nil, errIncompleteSummaryGroup
		}
		ranks[i] = payeeRank{Keyless: key == keylessPayee, Payments: count, PayeeKey: key}
	}
	slices.SortFunc(ranks, comparePayeeRanks)
	return ranks, nil
}

func uncategorisedCurrencyGroups(payeeKeys []string) []golem.GroupOption[Event] {
	payeeKey := Events.PayeeKey.Dimension()
	currency := Events.Currency.Dimension()
	return []golem.GroupOption[Event]{
		Events.GroupWhere(golem.And(uncategorisedPurchases(), Events.PayeeKey.In(payeeKeys...))),
		Events.GroupDimensions(payeeKey, currency),
		Events.GroupMeasures(Events.Amount.Sum(), Events.CountAll(), Events.Date.Max()),
		Events.GroupOrderBy(payeeKey.Asc(), currency.Asc()),
	}
}

type eventGrouper interface {
	GroupBy(ctx context.Context, request golem.GroupRequest[Event]) ([]golem.GroupRow[Event], error)
}

func allGroups(ctx context.Context, events eventGrouper, options ...golem.GroupOption[Event]) ([]golem.GroupRow[Event], error) {
	var all []golem.GroupRow[Event]
	for skip := 0; ; skip += groupPageSize {
		page, err := events.GroupBy(ctx, Events.GroupBy(
			append(slices.Clone(options), Events.GroupSkip(skip), Events.GroupTake(groupPageSize))...))
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < groupPageSize {
			return all, nil
		}
	}
}

func uncategorisedPayeesOf(rankedKeys []string, groups []golem.GroupRow[Event]) ([]UncategorisedPayee, error) {
	payees := make([]UncategorisedPayee, len(rankedKeys))
	position := make(map[string]int, len(rankedKeys))
	for i, payeeKey := range rankedKeys {
		if payeeKey != keylessPayee {
			payees[i].PayeeKey = &rankedKeys[i]
		}
		position[payeeKey] = i
	}
	for _, group := range groups {
		payeeKey, total, lastOn, err := payeeCurrencyGroupOf(group)
		if err != nil {
			return nil, err
		}
		payee := &payees[position[payeeKey]]
		payee.Totals = append(payee.Totals, total)
		payee.PaymentCount += total.Count
		if payee.LastBookedOn.String() < lastOn.String() {
			payee.LastBookedOn = lastOn
		}
	}
	return slices.DeleteFunc(payees, func(payee UncategorisedPayee) bool { return payee.PaymentCount == 0 }), nil
}

func payeeCurrencyGroupOf(group golem.GroupRow[Event]) (string, PayeeTotal, golem.Date, error) {
	payeeKey, hasKey := golem.GroupValue(group, Events.PayeeKey.Dimension()).Get()
	currency, hasCurrency := golem.GroupValue(group, Events.Currency.Dimension()).Get()
	sum, hasSum := golem.GroupValue(group, Events.Amount.Sum()).Get()
	count, hasCount := golem.GroupValue(group, Events.CountAll()).Get()
	lastOn, hasDate := golem.GroupValue(group, Events.Date.Max()).Get()
	if !hasKey || !hasCurrency || !hasSum || !hasCount || !hasDate {
		return "", PayeeTotal{}, golem.Date{}, errIncompleteSummaryGroup
	}
	total, exact := sum.Decimal()
	if !exact {
		return "", PayeeTotal{}, golem.Date{}, fmt.Errorf("payee total %q is not a decimal", sum)
	}
	return payeeKey, PayeeTotal{Currency: currency, Total: total, Count: int32(count)}, lastOn, nil
}

func payeeLooksByKey(ctx context.Context, userID golem.UUID, payeeKeys []string) (map[string]payeeLook, error) {
	owners := make(map[string]payeeOwner, len(payeeKeys))
	for _, payeeKey := range payeeKeys {
		owners[payeeKey] = payeeOwner{userID: userID, key: payeeKey}
	}
	if len(owners) == 0 {
		return map[string]payeeLook{}, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	looks, err := payeeLooksOf(ctx, system, owners)
	if err != nil {
		return nil, err
	}
	var unnamed []string
	for _, payeeKey := range payeeKeys {
		if looks[payeeKey].name == "" {
			unnamed = append(unnamed, payeeKey)
		}
	}
	if len(unnamed) == 0 {
		return looks, nil
	}
	faces, err := eventFacesOf(ctx, system, Events.Where(golem.And(Events.UserID.Eq(userID), Events.PayeeKey.In(unnamed...))),
		Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()))
	if err != nil {
		return nil, err
	}
	for _, face := range faces {
		if look := looks[face.payeeKey]; look.name == "" {
			look.name = face.bankName()
			looks[face.payeeKey] = look
		}
	}
	return looks, nil
}

// EventsToCheck pages through the calling user's events that are in doubt (any doubt other
// than none) in transaction feed order, using keyset paging over request. It only reads,
// through the Principal caller.
func EventsToCheck(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[EventsToCheckArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	rows, next, err := TransactionFeedPage(ctx, caller, Events.Doubt.Ne(DoubtNone), request.State(), int(request.Take()))
	if err != nil {
		return golem.PageBatch[golem.Row[Event]]{}, err
	}
	return golem.PageItems(rows, uint32(len(rows)), next), nil
}

// SimilarPayees pages through the payees similar to request's PayeeKey, most paid first.
// Similar payees share the source payee's lookup name and have no category filed. When
// CategoryID is given, payees whose payments are mostly already in that category are left
// out. An invalid payee key is refused. It only reads, through the Principal caller, and
// returns ErrSystemNotBound when no system is bound.
func SimilarPayees(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[SimilarPayeesArgs]) (golem.PageBatch[SimilarPayee], error) {
	var failed golem.PageBatch[SimilarPayee]
	args := request.Arguments()
	outside := golem.Null[golem.UUID]{}
	outside.Value, outside.Valid = args.CategoryID.Get()
	standings, err := similarStandings(ctx, caller.Events, caller.PayeeRules, similarPayeesOperation, similarTo{payeeKey: args.PayeeKey, outside: outside})
	if err != nil {
		return failed, err
	}
	page, err := mostPaidFirst(similarPayeesOperation).page(standings.ranks(), request.State(), int(request.Take()))
	if err != nil {
		return failed, err
	}
	similar, err := similarPayeesRanked(ctx, caller, standings, page.items)
	if err != nil {
		return failed, err
	}
	return pageItemsOf(page, similar), nil
}

type similarTo struct {
	payeeKey string
	outside  golem.Null[golem.UUID]
}

func similarStandings(ctx context.Context, events eventGrouper, rules payeeRuleReader, operation string, of similarTo) (payeeStandings, error) {
	source, err := validatedPayeeKey(operation, "payeeKey", of.payeeKey)
	if err != nil {
		return nil, err
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	identities, err := payeeIdentitiesOf(ctx, system.PayeeIdentities, golem.ActorFrom[Actor](ctx).UserID, nil)
	if err != nil {
		return nil, err
	}
	filed, err := filedPayeeKeys(ctx, rules)
	if err != nil {
		return nil, err
	}
	candidates := similarPayeeKeys(source, identities, filed)
	if len(candidates) == 0 {
		return nil, nil
	}
	standings, err := standingsOf(ctx, events, candidates)
	if err != nil || !of.outside.Valid {
		return standings, err
	}
	return standings.outside(of.outside.Value), nil
}

func similarPayeesRanked(ctx context.Context, caller *Caller[Principal], standings payeeStandings, ranks []payeeRank) ([]SimilarPayee, error) {
	if len(ranks) == 0 {
		return []SimilarPayee{}, nil
	}
	payeeKeys := make([]string, len(ranks))
	for i, rank := range ranks {
		payeeKeys[i] = rank.PayeeKey
	}
	looks, err := payeeLooksByKey(ctx, golem.ActorFrom[Actor](ctx).UserID, payeeKeys)
	if err != nil {
		return nil, err
	}
	categories, err := categoryRefs(ctx, caller)
	if err != nil {
		return nil, err
	}
	byKey := standings.byPayeeKey()
	similar := make([]SimilarPayee, len(ranks))
	for i, rank := range ranks {
		standing := byKey[rank.PayeeKey]
		similar[i] = SimilarPayee{
			PayeeKey: standing.payeeKey, Name: looks[standing.payeeKey].name, Logo: looks[standing.payeeKey].logo,
			Category: categories[standing.dominantCategory()], PaymentCount: standing.count,
		}
	}
	return similar, nil
}

func filedPayeeKeys(ctx context.Context, rules payeeRuleReader) (map[string]bool, error) {
	rows, err := rules.FindMany(ctx,
		PayeeRules.Where(PayeeRules.CategoryID.IsNotNull()),
		PayeeRules.Select(PayeeRules.PayeeKey))
	if err != nil {
		return nil, err
	}
	filed := make(map[string]bool, len(rows))
	for _, row := range rows {
		payeeKey, err := selectedValue(row, PayeeRules.PayeeKey)
		if err != nil {
			return nil, err
		}
		filed[payeeKey] = true
	}
	return filed, nil
}

type payeeStanding struct {
	payeeKey   string
	count      int32
	byCategory map[golem.Null[golem.UUID]]int32
}

type payeeStandings []payeeStanding

func standingsOf(ctx context.Context, events eventGrouper, payeeKeys []string) (payeeStandings, error) {
	payeeKey := Events.PayeeKey.Dimension()
	category := Events.CategoryID.Dimension()
	groups, err := allGroups(ctx, events,
		Events.GroupWhere(golem.And(Events.Kind.Eq(EventPurchase), Events.PayeeKey.In(payeeKeys...))),
		Events.GroupDimensions(payeeKey, category),
		Events.GroupMeasures(Events.CountAll()),
		Events.GroupOrderBy(payeeKey.Asc(), category.Asc()),
	)
	if err != nil {
		return nil, err
	}
	var standings payeeStandings
	position := map[string]int{}
	for _, group := range groups {
		key, hasKey := golem.GroupValue(group, payeeKey).Get()
		categoryValue := golem.GroupValue(group, category)
		count, hasCount := golem.GroupValue(group, Events.CountAll()).Get()
		if !hasKey || !hasCount || !categoryValue.IsSelected() {
			return nil, errIncompleteSummaryGroup
		}
		categoryID, categorised := categoryValue.Get()
		at, listed := position[key]
		if !listed {
			at = len(standings)
			position[key] = at
			standings = append(standings, payeeStanding{payeeKey: key, byCategory: map[golem.Null[golem.UUID]]int32{}})
		}
		standings[at].count += int32(count)
		standings[at].byCategory[golem.Null[golem.UUID]{Value: categoryID, Valid: categorised}] += int32(count)
	}
	return standings, nil
}

func (standings payeeStandings) ranks() []payeeRank {
	ranks := make([]payeeRank, len(standings))
	for i, standing := range standings {
		ranks[i] = payeeRank{Payments: int64(standing.count), PayeeKey: standing.payeeKey}
	}
	slices.SortFunc(ranks, comparePayeeRanks)
	return ranks
}

func (standings payeeStandings) outside(categoryID golem.UUID) payeeStandings {
	return slices.DeleteFunc(standings, func(standing payeeStanding) bool { return standing.dominantCategory() == categoryID })
}

func (standings payeeStandings) payeeKeys() []string {
	keys := make([]string, len(standings))
	for i, standing := range standings {
		keys[i] = standing.payeeKey
	}
	return keys
}

func (standings payeeStandings) byPayeeKey() map[string]payeeStanding {
	byKey := make(map[string]payeeStanding, len(standings))
	for _, standing := range standings {
		byKey[standing.payeeKey] = standing
	}
	return byKey
}

func (standing payeeStanding) dominantCategory() golem.UUID {
	var dominant golem.UUID
	var most int32
	for category, count := range standing.byCategory {
		if category.Valid && count > most {
			dominant, most = category.Value, count
		}
	}
	if most*2 <= standing.count {
		return golem.UUID{}
	}
	return dominant
}

func categoryRefs(ctx context.Context, caller *Caller[Principal]) (map[golem.UUID]*CategoryRef, error) {
	rows, err := caller.Categories.FindMany(ctx,
		Categories.Where(golem.All[Category]()),
		Categories.Select(Categories.ID, Categories.Name, Categories.Color, Categories.BuiltinKey))
	if err != nil {
		return nil, err
	}
	refs := make(map[golem.UUID]*CategoryRef, len(rows))
	for _, row := range rows {
		ref, err := categoryRefOf(row)
		if err != nil {
			return nil, err
		}
		refs[ref.ID] = &ref
	}
	return refs, nil
}

// WatchOwnReviewEvents is the live-query scope for the events behind UncategorisedPayees: all of the
// actor's events. It never fails.
func WatchOwnReviewEvents(_ context.Context, actor Actor, _ UncategorisedPayeesArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnReviewPayeeIdentities is the live-query scope for the payee identities behind UncategorisedPayees: all of the
// actor's payee identities. It never fails.
func WatchOwnReviewPayeeIdentities(_ context.Context, actor Actor, _ UncategorisedPayeesArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchReviewLogoImages is the live-query scope for the logo images behind UncategorisedPayees: every logo image,
// since images are shared between users. It never fails.
func WatchReviewLogoImages(context.Context, Actor, UncategorisedPayeesArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

// WatchOwnEventsToCheck is the live-query scope for the events behind EventsToCheck: all of the
// actor's events. It never fails.
func WatchOwnEventsToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnRecordsToCheck is the live-query scope for the records behind EventsToCheck: all of the
// actor's records. It never fails.
func WatchOwnRecordsToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnCategoriesToCheck is the live-query scope for the categories behind EventsToCheck: all of the
// actor's categories. It never fails.
func WatchOwnCategoriesToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchOwnPayeeRulesToCheck is the live-query scope for the payee rules behind EventsToCheck: all of the
// actor's payee rules. It never fails.
func WatchOwnPayeeRulesToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchOwnSeriesToCheck is the live-query scope for the recurring series behind EventsToCheck: all of the
// actor's recurring series. It never fails.
func WatchOwnSeriesToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchOwnPayeeIdentitiesToCheck is the live-query scope for the payee identities behind EventsToCheck: all of the
// actor's payee identities. It never fails.
func WatchOwnPayeeIdentitiesToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchLogoImagesToCheck is the live-query scope for the logo images behind EventsToCheck: every logo image,
// since images are shared between users. It never fails.
func WatchLogoImagesToCheck(context.Context, Actor, EventsToCheckArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

// WatchOwnAccountsToCheck is the live-query scope for the accounts behind EventsToCheck: all of the
// actor's accounts. It never fails.
func WatchOwnAccountsToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnBankSessionsToCheck is the live-query scope for the bank sessions behind EventsToCheck: all of the
// actor's bank sessions. It never fails.
func WatchOwnBankSessionsToCheck(_ context.Context, actor Actor, _ EventsToCheckArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// WatchOwnSimilarEvents is the live-query scope for the events behind SimilarPayees: all of the
// actor's events. It never fails.
func WatchOwnSimilarEvents(_ context.Context, actor Actor, _ SimilarPayeesArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnSimilarRules is the live-query scope for the payee rules behind SimilarPayees: all of the
// actor's payee rules. It never fails.
func WatchOwnSimilarRules(_ context.Context, actor Actor, _ SimilarPayeesArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchOwnSimilarCategories is the live-query scope for the categories behind SimilarPayees: all of the
// actor's categories. It never fails.
func WatchOwnSimilarCategories(_ context.Context, actor Actor, _ SimilarPayeesArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchOwnSimilarPayeeIdentities is the live-query scope for the payee identities behind SimilarPayees: all of the
// actor's payee identities. It never fails.
func WatchOwnSimilarPayeeIdentities(_ context.Context, actor Actor, _ SimilarPayeesArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchSimilarLogoImages is the live-query scope for the logo images behind SimilarPayees: every logo image,
// since images are shared between users. It never fails.
func WatchSimilarLogoImages(context.Context, Actor, SimilarPayeesArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
