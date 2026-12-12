package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/merchants"
)

type payeeRuleReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[PayeeRule]) ([]golem.Row[PayeeRule], error)
}

type payeeRuleWriter interface {
	payeeRuleReader
	Upsert(ctx context.Context, target golem.MutationTarget[PayeeRule], create PayeeRuleCreateInput, update PayeeRuleUpdateInput, projection ...golem.Projection[PayeeRule]) (golem.Row[PayeeRule], error)
	UpdateMany(ctx context.Context, where golem.Predicate[PayeeRule], input PayeeRuleUpdateManyInput) (int64, error)
}

type payeeRuleState struct {
	sameAs   golem.Null[string]
	source   AliasSource
	category golem.Null[golem.UUID]
}

func payeeRuleStates(ctx context.Context, rules payeeRuleReader, userID golem.UUID, keys ...string) (map[string]payeeRuleState, error) {
	predicate := PayeeRules.UserID.Eq(userID)
	if len(keys) > 0 {
		predicate = predicate.And(PayeeRules.PayeeKey.In(keys...))
	}
	rows, err := rules.FindMany(ctx, PayeeRules.Where(predicate),
		PayeeRules.Select(PayeeRules.PayeeKey, PayeeRules.SameAs, PayeeRules.SameAsSource, PayeeRules.CategoryID))
	if err != nil {
		return nil, err
	}
	states := make(map[string]payeeRuleState, len(rows))
	for _, row := range rows {
		fields := rowFields[PayeeRule]{row: row}
		key := required(&fields, PayeeRules.PayeeKey)
		state := payeeRuleState{
			sameAs:   optional(&fields, PayeeRules.SameAs),
			source:   required(&fields, PayeeRules.SameAsSource),
			category: optional(&fields, PayeeRules.CategoryID),
		}
		if fields.err != nil {
			return nil, fields.err
		}
		states[key] = state
	}
	return states, nil
}

func payeeResolverOf(states map[string]payeeRuleState) ledger.PayeeRules {
	rules := make(ledger.PayeeRules, len(states))
	for key, state := range states {
		rules[key] = ledger.PayeeRule{PayeeKey: key, SameAs: state.sameAs.Value}
	}
	return rules
}

func resolvedPayeeKey(ctx context.Context, rules payeeRuleReader, userID golem.UUID, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	states, err := payeeRuleStates(ctx, rules, userID)
	if err != nil {
		return "", err
	}
	return payeeResolverOf(states).Resolve(key), nil
}

func aliasesInto(ctx context.Context, rules payeeRuleReader, userID golem.UUID, keys []string) ([]ledger.PayeeRule, error) {
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		seen[key] = true
	}
	var aliases []ledger.PayeeRule
	for frontier := keys; len(frontier) > 0; {
		rows, err := rules.FindMany(ctx,
			PayeeRules.Where(golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.SameAs.In(frontier...))),
			PayeeRules.Select(PayeeRules.PayeeKey, PayeeRules.SameAs))
		if err != nil {
			return nil, err
		}
		frontier = nil
		for _, row := range rows {
			fields := rowFields[PayeeRule]{row: row}
			alias := ledger.PayeeRule{PayeeKey: required(&fields, PayeeRules.PayeeKey), SameAs: optional(&fields, PayeeRules.SameAs).Value}
			if fields.err != nil {
				return nil, fields.err
			}
			if seen[alias.PayeeKey] {
				continue
			}
			seen[alias.PayeeKey] = true
			aliases = append(aliases, alias)
			frontier = append(frontier, alias.PayeeKey)
		}
	}
	return aliases, nil
}

func aliasPayee(ctx context.Context, rules payeeRuleWriter, userID golem.UUID, key, target string, source AliasSource) error {
	states, err := payeeRuleStates(ctx, rules, userID, key, target)
	if err != nil {
		return err
	}
	if _, err := rules.Upsert(ctx, PayeeRules.UserID_PayeeKey.Value(userID, key),
		PayeeRules.Create(PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(key), PayeeRules.SameAs.Create(target), PayeeRules.SameAsSource.Create(source)),
		PayeeRules.Update(PayeeRules.SameAs.Set(target), PayeeRules.SameAsSource.Set(source))); err != nil {
		return err
	}
	if target == key {
		return nil
	}
	if category := states[key].category; source == AliasUser && category.Valid && !states[target].category.Valid {
		if _, err := rules.Upsert(ctx, PayeeRules.UserID_PayeeKey.Value(userID, target),
			PayeeRules.Create(PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(target), PayeeRules.CategoryID.Create(category.Value)),
			PayeeRules.Update(PayeeRules.CategoryID.Set(category.Value))); err != nil {
			return err
		}
	}
	followers := golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.SameAs.Eq(key), PayeeRules.PayeeKey.Ne(key))
	if source != AliasUser {
		followers = followers.And(PayeeRules.SameAsSource.Ne(AliasUser))
	}
	_, err = rules.UpdateMany(ctx, followers, PayeeRules.UpdateMany(PayeeRules.SameAs.Set(target)))
	return err
}

func mergePayeesByWebsite(ctx context.Context, system System[Principal], userID golem.UUID) (int, error) {
	var written int
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		written = 0
		identities, err := payeeIdentitiesOf(ctx, tx.PayeeIdentities, userID, nil)
		if err != nil {
			return err
		}
		states, err := payeeRuleStates(ctx, tx.PayeeRules, userID)
		if err != nil {
			return err
		}
		activity, err := payeeActivityOf(ctx, tx, userID)
		if err != nil {
			return err
		}
		websites := make([]merchants.PayeeWebsite, 0, len(identities))
		for key, identity := range identities {
			websites = append(websites, merchants.PayeeWebsite{
				PayeeKey:          key,
				Name:              identity.name,
				Payments:          activity[key].payments,
				Website:           identity.domain,
				DescriptorWebsite: merchantWebsiteDomain(identity.descriptorWebsite.Value),
				Processor:         identity.descriptorProcessor.Value,
				Merchant:          identity.providerMerchant(),
				FirstSeen:         activity[key].firstSeen,
				UserRuled:         states[key].source == AliasUser,
			})
		}
		merged := map[string]bool{}
		for _, merge := range merchants.SharedWebsiteMerges(websites) {
			merged[merge.PayeeKey] = true
			if states[merge.PayeeKey].sameAs.Value == merge.SameAs {
				continue
			}
			if err := aliasPayee(ctx, tx.PayeeRules, userID, merge.PayeeKey, merge.SameAs, AliasWebsite); err != nil {
				return err
			}
			written++
		}
		var lapsed []string
		for key, state := range states {
			if state.source == AliasWebsite && !merged[key] {
				lapsed = append(lapsed, key)
			}
		}
		if len(lapsed) == 0 {
			return nil
		}
		written += len(lapsed)
		return lapseWebsiteMerges(ctx, tx.PayeeRules, userID, lapsed, states)
	}, golem.RetryConflicts(payeeConflictRetries))
	return written, err
}

func lapseWebsiteMerges(ctx context.Context, rules payeeRuleWriter, userID golem.UUID, lapsed []string, states map[string]payeeRuleState) error {
	for _, key := range lapsed {
		inherited := states[states[key].sameAs.Value].category
		if states[key].category.Valid || !inherited.Valid {
			continue
		}
		if _, err := rules.UpdateMany(ctx, golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.PayeeKey.Eq(key)),
			PayeeRules.UpdateMany(PayeeRules.CategoryID.Set(inherited.Value))); err != nil {
			return err
		}
	}
	_, err := rules.UpdateMany(ctx,
		golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.SameAsSource.Eq(AliasWebsite), PayeeRules.PayeeKey.In(lapsed...)),
		PayeeRules.UpdateMany(PayeeRules.SameAs.Null(), PayeeRules.SameAsSource.Set(AliasNone)))
	return err
}

type payeeActivity struct {
	firstSeen time.Time
	payments  int
}

func payeeActivityOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (map[string]payeeActivity, error) {
	activity := map[string]payeeActivity{}
	err := forEachLedgerRecord(ctx, tx.Records, userID, func(loaded loadedRecord) {
		key := ledger.PayeeKeyOf(loaded.record)
		if key == "" {
			return
		}
		seen, known := activity[key]
		if !known || loaded.record.EffectiveDate.Before(seen.firstSeen) {
			seen.firstSeen = loaded.record.EffectiveDate
		}
		seen.payments++
		activity[key] = seen
	})
	return activity, err
}

func mergePayeesAndRegroup(ctx context.Context, system System[Principal], userID golem.UUID, keyChanges payeeKeyChanges) (LedgerRegroup, error) {
	if _, err := mergePayeesByWebsite(ctx, system, userID); err != nil {
		return LedgerRegroup{}, err
	}
	return regroupLedger(ctx, system, userID, keyChanges)
}
