package store

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

const (
	payeeProfileOperation = "payeeProfile"
	maxPayeeAliases       = 100
)

var errEveryAliasFound = errors.New("every alias of the payee has been found")

// PayeeProfileArgs names the payee, by payee key, whose profile is requested.
type PayeeProfileArgs struct {
	// PayeeKey identifies the payee whose aliases and payment history should be summarised.
	PayeeKey string `golem:"graphql=payeeKey"`
}

// PayeeProfileView is the profile of one payee. Aliases lists the other payees merged into
// it, ordered by name. OwnAccount says the user marked the payee as one of their own
// accounts. Category is the category filed for the payee, or else the category of its latest
// non-move payment, and is nil when there is none. Flow is nil when the payee has no
// counted events.
type PayeeProfileView struct {
	// Aliases lists other payee identities merged into this one.
	Aliases []PayeeMerge `golem:"graphql=aliases"`
	// OwnAccount reports whether this payee is one of the user’s own accounts.
	OwnAccount bool `golem:"graphql=ownAccount"`
	// Category is the category currently associated with the payee.
	Category *golem.Row[Category] `golem:"graphql=category"`
	// Flow summarises the directions of money flow for the payee.
	Flow *PayeeFlowView `golem:"graphql=flow"`
}

// PayeeProfile returns the profile of the payee args.PayeeKey for the calling user: merged
// aliases, own-account flag, category and money flow. An invalid payee key is refused
// with a validation error. It only reads, through the Principal caller.
func PayeeProfile(ctx context.Context, caller *Caller[Principal], args PayeeProfileArgs) (PayeeProfileView, error) {
	key, err := validatedPayeeKey(payeeProfileOperation, "payeeKey", args.PayeeKey)
	if err != nil {
		return PayeeProfileView{}, err
	}
	aliases, err := payeeAliases(ctx, caller, key)
	if err != nil {
		return PayeeProfileView{}, err
	}
	rule, err := filedPayeeRule(ctx, caller, key)
	if err != nil {
		return PayeeProfileView{}, err
	}
	category, err := payeeCategory(ctx, caller, key, rule.category)
	if err != nil {
		return PayeeProfileView{}, err
	}
	flow, err := payeeFlowOf(ctx, caller, key)
	if err != nil {
		return PayeeProfileView{}, err
	}
	return PayeeProfileView{Aliases: aliases, OwnAccount: rule.ownAccount, Category: category, Flow: flow}, nil
}

type filedRule struct {
	category   golem.Null[golem.UUID]
	ownAccount bool
}

func payeeAliases(ctx context.Context, caller *Caller[Principal], key string) ([]PayeeMerge, error) {
	merged, err := mergedPayeeKeys(ctx, caller, key)
	if err != nil || len(merged) == 0 {
		return []PayeeMerge{}, err
	}
	found := make(map[string]PayeeMerge, len(merged))
	err = forEachPage(payeePageSize,
		func(after []golem.ReadOption[Event]) ([]golem.UUID, error) {
			return payeeEventIDs(ctx, caller, key, after)
		},
		idItself,
		Events.ByID.Value,
		func(page []golem.UUID) error {
			merges, err := LoadEventPayeeMerges(ctx, page, PayeeFieldArgs{})
			if err != nil {
				return err
			}
			for _, merge := range merges {
				if merge == nil {
					continue
				}
				if _, seen := found[merge.PayeeKey]; !seen {
					found[merge.PayeeKey] = *merge
				}
			}
			if len(found) >= len(merged) {
				return errEveryAliasFound
			}
			return nil
		})
	if err != nil && !errors.Is(err, errEveryAliasFound) {
		return nil, err
	}
	return slices.SortedFunc(maps.Values(found), func(a, b PayeeMerge) int { return cmp.Compare(a.Name, b.Name) }), nil
}

func mergedPayeeKeys(ctx context.Context, caller *Caller[Principal], key string) ([]string, error) {
	aliases, err := aliasesInto(ctx, caller.PayeeRules, golem.ActorFrom[Actor](ctx).UserID, []string{key})
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, min(len(aliases), maxPayeeAliases))
	for _, alias := range aliases[:min(len(aliases), maxPayeeAliases)] {
		keys = append(keys, alias.PayeeKey)
	}
	return keys, nil
}

func payeeEventIDs(ctx context.Context, caller *Caller[Principal], key string, after []golem.ReadOption[Event]) ([]golem.UUID, error) {
	rows, err := caller.Events.FindMany(ctx, append([]golem.ReadOption[Event]{
		Events.Where(Events.PayeeKey.Eq(key)),
		Events.OrderBy(Events.ID.Asc()),
		Events.Take(payeePageSize),
		Events.Select(Events.ID),
	}, after...)...)
	if err != nil {
		return nil, err
	}
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		id, found := golem.Value(row, Events.ID).Get()
		if !found {
			return nil, errIncompleteRow
		}
		ids[i] = id
	}
	return ids, nil
}

func payeeCategory(ctx context.Context, caller *Caller[Principal], key string, filed golem.Null[golem.UUID]) (*golem.Row[Category], error) {
	categoryID := filed
	if !categoryID.Valid {
		var err error
		if categoryID, err = latestPaymentCategory(ctx, caller, key); err != nil || !categoryID.Valid {
			return nil, err
		}
	}
	row, found, err := caller.Categories.FindFirst(ctx, Categories.Where(Categories.ID.Eq(categoryID.Value)), Categories.Select(Categories.ID))
	if err != nil || !found {
		return nil, err
	}
	return &row, nil
}

func filedPayeeRule(ctx context.Context, caller *Caller[Principal], key string) (filedRule, error) {
	row, found, err := caller.PayeeRules.FindFirst(ctx, PayeeRules.Where(PayeeRules.PayeeKey.Eq(key)), PayeeRules.Select(PayeeRules.CategoryID, PayeeRules.OwnAccount))
	if err != nil || !found {
		return filedRule{}, err
	}
	fields := rowFields[PayeeRule]{row: row}
	rule := filedRule{category: optional(&fields, PayeeRules.CategoryID), ownAccount: required(&fields, PayeeRules.OwnAccount)}
	return rule, fields.err
}

func latestPaymentCategory(ctx context.Context, caller *Caller[Principal], key string) (golem.Null[golem.UUID], error) {
	row, found, err := caller.Events.FindFirst(ctx,
		Events.Where(golem.And(Events.PayeeKey.Eq(key), Events.Kind.Ne(EventMove))),
		Events.OrderBy(Events.Date.Desc(), Events.ID.Desc()),
		Events.Select(Events.CategoryID))
	if err != nil || !found {
		return golem.Null[golem.UUID]{}, err
	}
	fields := rowFields[Event]{row: row}
	category := optional(&fields, Events.CategoryID)
	return category, fields.err
}

// WatchProfileEvents is the live-query scope for PayeeProfile's events: the actor's events
// for args.PayeeKey. It never fails.
func WatchProfileEvents(_ context.Context, actor Actor, args PayeeProfileArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID).And(Events.PayeeKey.Eq(args.PayeeKey)), nil
}

// WatchProfileRules is the live-query scope for PayeeProfile's payee rules: all of the
// actor's rules. It never fails.
func WatchProfileRules(_ context.Context, actor Actor, _ PayeeProfileArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchProfileCategories is the live-query scope for PayeeProfile's category: all of the
// actor's categories. It never fails.
func WatchProfileCategories(_ context.Context, actor Actor, _ PayeeProfileArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchProfilePayeeIdentities is the live-query scope for PayeeProfile's aliases: all of
// the actor's payee identities. It never fails.
func WatchProfilePayeeIdentities(_ context.Context, actor Actor, _ PayeeProfileArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}
