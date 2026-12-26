package store

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

// payeeKeyMove records that the payee key from now resolves to the payee key to.
type payeeKeyMove struct {
	from string
	to   string
}

// payeeKeyMoves finds the payee keys that changed since the events were stored. It looks at each
// stored event whose key is not keyless, is not used by any planned event, whose face record is loaded
// and whose key is not itself aliased to another payee, and works out the key its face now resolves to
// under the user's payee rules.
// A key whose stored events all resolve to one other, non-keyless key becomes a move. A key whose
// events resolve to several keys, or to the keyless one, is returned in ambiguous with its sorted
// destinations and is not moved. It has no side effects.
func payeeKeyMoves(book ledgerBook, planned []plannedEvent, stored storedEvents) (moves []payeeKeyMove, ambiguous map[string][]string) {
	rules := ledger.PayeeRulesOf(book.input.PayeeRules)
	plannedKeys := map[string]bool{}
	for _, event := range planned {
		plannedKeys[event.row.payeeKey] = true
	}
	destinations := map[string]map[string]bool{}
	for _, event := range stored.byFace {
		from := event.row.payeeKey
		face, loaded := book.records[event.row.faceRecordID.String()]
		if from == keylessPayee || plannedKeys[from] || !loaded || rules.Resolve(from) != from {
			continue
		}
		to := rules.Resolve(ledger.PayeeKeyOf(face))
		if to == from {
			continue
		}
		if destinations[from] == nil {
			destinations[from] = map[string]bool{}
		}
		destinations[from][to] = true
	}
	ambiguous = map[string][]string{}
	for _, from := range slices.Sorted(maps.Keys(destinations)) {
		targets := slices.Sorted(maps.Keys(destinations[from]))
		if len(targets) != 1 || targets[0] == keylessPayee {
			ambiguous[from] = targets
			continue
		}
		moves = append(moves, payeeKeyMove{from: from, to: targets[0]})
	}
	return moves, ambiguous
}

// payeeKeyConflict records a move that could not carry one setting because the new key already has it:
// "identity", "rule" or "website".
type payeeKeyConflict struct {
	payeeKeyMove
	setting string
}

// payeeIdentityChoice records that several old keys with an identity merged into the key to, and that
// the identity of chosen was kept out of those in among.
type payeeIdentityChoice struct {
	to     string
	chosen string
	among  []string
}

// followPayeeKeyMoves carries the user's own data from each old payee key to its new one, inside the
// transaction that plans a regroup when payee key changes are followed.
// Provider identities are merged first (moveProviderIdentities). Then, per move, the payee rule, the
// user-entered website, the aliases pointing at the old key and the recurring series of user origin or
// dismissed status are re-pointed to the new key. A rule or website that cannot move because the new
// key already has one is left in place and returned as a conflict; merged identities are returned as
// choices. It fails on a storage error.
func followPayeeKeyMoves(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, moves []payeeKeyMove) (conflicts []payeeKeyConflict, choices []payeeIdentityChoice, err error) {
	if conflicts, choices, err = moveProviderIdentities(ctx, tx, userID, moves); err != nil {
		return nil, nil, err
	}
	for _, move := range moves {
		ruleMoved, err := movePayeeRule(ctx, tx, userID, move)
		if err != nil {
			return nil, nil, err
		}
		if !ruleMoved {
			conflicts = append(conflicts, payeeKeyConflict{payeeKeyMove: move, setting: "rule"})
		}
		websiteMoved, err := moveUserWebsite(ctx, tx, userID, move)
		if err != nil {
			return nil, nil, err
		}
		if !websiteMoved {
			conflicts = append(conflicts, payeeKeyConflict{payeeKeyMove: move, setting: "website"})
		}
		if err := retargetPayeeAliases(ctx, tx, userID, move); err != nil {
			return nil, nil, err
		}
		if _, err := tx.RecurringSerieses.UpdateMany(ctx,
			golem.And(RecurringSerieses.UserID.Eq(userID), RecurringSerieses.PayeeKey.Eq(move.from),
				golem.Or(RecurringSerieses.Origin.Eq(RecurringUser), RecurringSerieses.Status.Eq(RecurringDismissed))),
			RecurringSerieses.UpdateMany(RecurringSerieses.PayeeKey.Set(move.to))); err != nil {
			return nil, nil, err
		}
	}
	return conflicts, choices, nil
}

// moveProviderIdentities moves the payee identities of old keys to their new keys. When the new key
// already has an identity, no old identity moves and each is reported as an "identity" conflict.
// Otherwise the identity ranked highest by latestAnswerFirst moves to the new key (movePayeeIdentity),
// and when several old keys had one, the choice is reported. Old identities that do not move are left
// as they are.
func moveProviderIdentities(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, moves []payeeKeyMove) ([]payeeKeyConflict, []payeeIdentityChoice, error) {
	sources := map[string][]string{}
	var keys []string
	for _, move := range moves {
		sources[move.to] = append(sources[move.to], move.from)
		keys = append(keys, move.from, move.to)
	}
	identities, err := payeeIdentitiesOf(ctx, tx.PayeeIdentities, userID, keys)
	if err != nil {
		return nil, nil, err
	}
	var kept []payeeKeyConflict
	var choices []payeeIdentityChoice
	for _, to := range slices.Sorted(maps.Keys(sources)) {
		identified := slices.DeleteFunc(slices.Clone(sources[to]), func(from string) bool { _, known := identities[from]; return !known })
		if _, known := identities[to]; known {
			for _, from := range identified {
				kept = append(kept, payeeKeyConflict{payeeKeyMove: payeeKeyMove{from: from, to: to}, setting: "identity"})
			}
			continue
		}
		if len(identified) == 0 {
			continue
		}
		chosen := slices.MaxFunc(identified, func(a, b string) int { return latestAnswerFirst(identities[a], identities[b], a, b) })
		if len(identified) > 1 {
			choices = append(choices, payeeIdentityChoice{to: to, chosen: chosen, among: identified})
		}
		moved, err := movePayeeIdentity(ctx, tx, userID, chosen, to, identities[chosen])
		if err != nil {
			return nil, nil, err
		}
		if !moved {
			kept = append(kept, payeeKeyConflict{payeeKeyMove: payeeKeyMove{from: chosen, to: to}, setting: "identity"})
		}
	}
	return kept, choices, nil
}

// latestAnswerFirst orders two identities for slices.MaxFunc so that the most trustworthy ranks
// highest: one named by the descriptor provider over one that is not, then the later descriptor check
// (a checked identity over an unchecked one), then the lexically smaller payee key.
func latestAnswerFirst(a, b payeeIdentity, keyA, keyB string) int {
	return cmp.Or(
		cmp.Compare(boolRank(a.nameSource == PayeeNamedByDescriptor), boolRank(b.nameSource == PayeeNamedByDescriptor)),
		compareChecked(a.descriptorCheckedAt, b.descriptorCheckedAt),
		strings.Compare(keyB, keyA),
	)
}

func boolRank(value bool) int {
	if value {
		return 1
	}
	return 0
}

// compareChecked orders optional check times, an unset time before any set one.
func compareChecked(a, b golem.Null[time.Time]) int {
	if a.Valid != b.Valid {
		return cmp.Compare(boolRank(a.Valid), boolRank(b.Valid))
	}
	return a.Value.Compare(b.Value)
}

// movePayeeIdentity copies identity to the payee key to and deletes the identity stored under from. It
// writes nothing and returns false when the key to already has an identity.
func movePayeeIdentity(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, from, to string, identity payeeIdentity) (bool, error) {
	if _, found, err := tx.PayeeIdentities.FindFirst(ctx, PayeeIdentities.Where(ownPayee(userID, to)), PayeeIdentities.Select(PayeeIdentities.ID)); err != nil || found {
		return false, err
	}
	_, err := tx.PayeeIdentities.Create(ctx, PayeeIdentities.Create(
		PayeeIdentities.UserID.Create(userID), PayeeIdentities.PayeeKey.Create(to),
		PayeeIdentities.DisplayName.Create(identity.name), PayeeIdentities.NameSource.Create(identity.nameSource),
		PayeeIdentities.Domain.Create(identity.domain), PayeeIdentities.DomainSource.Create(identity.domainSource),
		nullableCreate(identity.descriptorCheckedAt, PayeeIdentities.DescriptorCheckedAt.Create, PayeeIdentities.DescriptorCheckedAt.CreateNull),
		nullableCreate(identity.searchCheckedAt, PayeeIdentities.SearchCheckedAt.Create, PayeeIdentities.SearchCheckedAt.CreateNull),
		nullableCreate(identity.descriptorName, PayeeIdentities.DescriptorName.Create, PayeeIdentities.DescriptorName.CreateNull),
		nullableCreate(identity.descriptorWebsite, PayeeIdentities.DescriptorWebsite.Create, PayeeIdentities.DescriptorWebsite.CreateNull),
		nullableCreate(identity.descriptorNormalized, PayeeIdentities.DescriptorNormalized.Create, PayeeIdentities.DescriptorNormalized.CreateNull),
		nullableCreate(identity.descriptorKind, PayeeIdentities.DescriptorKind.Create, PayeeIdentities.DescriptorKind.CreateNull),
		nullableCreate(identity.descriptorConfidence, PayeeIdentities.DescriptorConfidence.Create, PayeeIdentities.DescriptorConfidence.CreateNull),
		nullableCreate(identity.descriptorVerified, PayeeIdentities.DescriptorVerified.Create, PayeeIdentities.DescriptorVerified.CreateNull),
		nullableCreate(identity.descriptorProcessor, PayeeIdentities.DescriptorProcessor.Create, PayeeIdentities.DescriptorProcessor.CreateNull),
		nullableCreate(identity.descriptorCategory, PayeeIdentities.DescriptorCategory.Create, PayeeIdentities.DescriptorCategory.CreateNull),
		nullableCreate(identity.descriptorSubcategory, PayeeIdentities.DescriptorSubcategory.Create, PayeeIdentities.DescriptorSubcategory.CreateNull),
		nullableCreate(identity.descriptorMerchantCategoryCode, PayeeIdentities.DescriptorMerchantCategoryCode.Create, PayeeIdentities.DescriptorMerchantCategoryCode.CreateNull),
	))
	if err != nil {
		return false, err
	}
	_, err = tx.PayeeIdentities.Delete(ctx, PayeeIdentities.UserID_PayeeKey.Value(userID, from))
	return err == nil, err
}

// movePayeeRule moves the payee rule of move.from to move.to, creating the new rule with the same
// category, alias source, own-account flag and account, and deleting the old one. An alias to the old
// key is re-pointed to the new key, and an alias to the new key is cleared. It returns false when the
// new key already has a rule and the old key had one, which is left in place; it returns true when
// there is nothing to move or the move was made.
func movePayeeRule(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, move payeeKeyMove) (bool, error) {
	rows, err := tx.PayeeRules.FindMany(ctx,
		PayeeRules.Where(golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.PayeeKey.In(move.from, move.to))),
		PayeeRules.Select(PayeeRules.ID, PayeeRules.PayeeKey, PayeeRules.CategoryID, PayeeRules.SameAs, PayeeRules.SameAsSource, PayeeRules.OwnAccount, PayeeRules.AccountID))
	if err != nil {
		return false, err
	}
	var old golem.Null[golem.Row[PayeeRule]]
	for _, row := range rows {
		key, _ := golem.Value(row, PayeeRules.PayeeKey).Get()
		if key == move.to {
			return len(rows) == 1, nil
		}
		old = golem.Null[golem.Row[PayeeRule]]{Value: row, Valid: true}
	}
	if !old.Valid {
		return true, nil
	}
	fields := rowFields[PayeeRule]{row: old.Value}
	id := required(&fields, PayeeRules.ID)
	category := optional(&fields, PayeeRules.CategoryID)
	sameAs := optional(&fields, PayeeRules.SameAs)
	source := required(&fields, PayeeRules.SameAsSource)
	ownAccount := required(&fields, PayeeRules.OwnAccount)
	account := optional(&fields, PayeeRules.AccountID)
	if fields.err != nil {
		return false, fields.err
	}
	switch sameAs.Value {
	case move.from:
		sameAs.Value = move.to
	case move.to:
		sameAs, source = golem.Null[string]{}, AliasNone
	}
	if _, err := tx.PayeeRules.Delete(ctx, PayeeRules.ByID.Value(id)); err != nil {
		return false, err
	}
	_, err = tx.PayeeRules.Create(ctx, PayeeRules.Create(
		PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(move.to),
		nullableCreate(category, PayeeRules.CategoryID.Create, PayeeRules.CategoryID.CreateNull),
		nullableCreate(sameAs, PayeeRules.SameAs.Create, PayeeRules.SameAs.CreateNull),
		PayeeRules.SameAsSource.Create(source), PayeeRules.OwnAccount.Create(ownAccount),
		nullableCreate(account, PayeeRules.AccountID.Create, PayeeRules.AccountID.CreateNull),
	))
	return err == nil, err
}

// moveUserWebsite moves a website the user entered from the old key's identity to the new key's.
// Nothing happens, and true is returned, when the old website was not entered by the user. When the
// new key already has a user website, nothing is written and false is returned. Otherwise the new
// key's identity is created, with the old display name as a bank-sourced name, or updated, with the
// website as user-entered, and the user-entered website of the old key is cleared.
func moveUserWebsite(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, move payeeKeyMove) (bool, error) {
	identities, err := payeeIdentitiesOf(ctx, tx.PayeeIdentities, userID, []string{move.from, move.to})
	if err != nil {
		return false, err
	}
	old, target := identities[move.from], identities[move.to]
	switch {
	case old.domainSource != PayeeDomainUser:
		return true, nil
	case target.domainSource == PayeeDomainUser:
		return false, nil
	}
	_, err = tx.PayeeIdentities.Upsert(ctx, PayeeIdentities.UserID_PayeeKey.Value(userID, move.to),
		PayeeIdentities.Create(
			PayeeIdentities.UserID.Create(userID), PayeeIdentities.PayeeKey.Create(move.to),
			PayeeIdentities.DisplayName.Create(old.name), PayeeIdentities.NameSource.Create(PayeeNamedByBank),
			PayeeIdentities.Domain.Create(old.domain), PayeeIdentities.DomainSource.Create(PayeeDomainUser),
		),
		PayeeIdentities.Update(PayeeIdentities.Domain.Set(old.domain), PayeeIdentities.DomainSource.Set(PayeeDomainUser)),
	)
	if err != nil {
		return false, err
	}
	_, err = forgetWebsites(ctx, tx, ownPayee(userID, move.from), PayeeDomainUser)
	return err == nil, err
}

// nullableCreate returns the create value that sets value, or the one that stores null when value is
// null.
func nullableCreate[V, C any](value golem.Null[V], set func(V) C, null func() C) C {
	if !value.Valid {
		return null()
	}
	return set(value.Value)
}

// retargetPayeeAliases re-points the user's rules that alias to the old key: the rule of the new key
// itself is cleared of its alias, and every other one now aliases to the new key.
func retargetPayeeAliases(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, move payeeKeyMove) error {
	aliasesOf := func(keys golem.Predicate[PayeeRule]) golem.Predicate[PayeeRule] {
		return golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.SameAs.Eq(move.from), keys)
	}
	if _, err := tx.PayeeRules.UpdateMany(ctx, aliasesOf(PayeeRules.PayeeKey.Eq(move.to)),
		PayeeRules.UpdateMany(PayeeRules.SameAs.Null(), PayeeRules.SameAsSource.Set(AliasNone))); err != nil {
		return err
	}
	_, err := tx.PayeeRules.UpdateMany(ctx, aliasesOf(PayeeRules.PayeeKey.Ne(move.to)), PayeeRules.UpdateMany(PayeeRules.SameAs.Set(move.to)))
	return err
}

// payeeKeysFollowed is the outcome of following payee key changes in one regroup: the moves made, the
// settings left behind as conflicts, the identity choices made and the keys that split across several
// destinations and were left.
type payeeKeysFollowed struct {
	moves     []payeeKeyMove
	conflicts []payeeKeyConflict
	choices   []payeeIdentityChoice
	ambiguous map[string][]string
}

// log writes one log line per move, conflict, identity choice and ambiguous key. It does nothing when
// there were no moves and no ambiguous keys, and stays silent when the dependencies are not installed.
func (followed payeeKeysFollowed) log(ctx context.Context, userID golem.UUID) {
	if len(followed.moves) == 0 && len(followed.ambiguous) == 0 {
		return
	}
	deps, err := installed()
	if err != nil {
		return
	}
	for _, move := range followed.moves {
		deps.Log.InfoContext(ctx, "payee key changed; your rules and series followed it", "user", userID.String(), "from", move.from, "to", move.to)
	}
	for _, conflict := range followed.conflicts {
		deps.Log.WarnContext(ctx, "payee key changed but the new key already has this setting; the old one was left", "user", userID.String(), "setting", conflict.setting, "from", conflict.from, "to", conflict.to)
	}
	for _, choice := range followed.choices {
		deps.Log.InfoContext(ctx, "several payee keys merged into one; the most recently checked accepted answer was kept", "user", userID.String(), "to", choice.to, "kept", choice.chosen, "among", choice.among)
	}
	for _, from := range slices.Sorted(maps.Keys(followed.ambiguous)) {
		deps.Log.WarnContext(ctx, "payee key split across several keys; its rules and series were left", "user", userID.String(), "from", from, "to", followed.ambiguous[from])
	}
}
