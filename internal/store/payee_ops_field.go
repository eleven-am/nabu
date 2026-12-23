package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

type payeeOwner struct {
	userID golem.UUID
	key    string
}

func (m seriesMerchant) owner() payeeOwner {
	return payeeOwner{userID: m.userID, key: m.payeeKey}
}

// LoadEventPayeeNames is the batch loader for an event's payee name: for each event ID it
// returns the identified payee name, or the bank's own name when the payee has not been
// identified. Every requested ID has an entry. It reads as the System and returns
// ErrSystemNotBound when none is bound. The args are unused.
func LoadEventPayeeNames(ctx context.Context, eventIDs []golem.UUID, _ PayeeFieldArgs) (map[golem.UUID]string, error) {
	names := make(map[golem.UUID]string, len(eventIDs))
	for _, id := range eventIDs {
		names[id] = ""
	}
	if len(eventIDs) == 0 {
		return names, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	faces, err := eventFacesByID(ctx, system, eventIDs)
	if err != nil {
		return nil, err
	}
	looks, err := payeeLooksOf(ctx, system, eventOwners(faces))
	if err != nil {
		return nil, err
	}
	for _, face := range faces {
		names[face.eventID] = looks[face.eventID].nameOr(face.bankName())
	}
	return names, nil
}

type payeeLook struct {
	name string
	logo *MerchantLogoRef
}

func (look payeeLook) nameOr(bankName string) string {
	if look.name == "" {
		return bankName
	}
	return look.name
}

func payeeLooksOf[K comparable](ctx context.Context, system System[Principal], owners map[K]payeeOwner) (map[K]payeeLook, error) {
	profiles, err := ownerProfiles(ctx, system, owners)
	if err != nil {
		return nil, err
	}
	found, err := foundLogoDomains(ctx, system, profileDomains(profiles))
	if err != nil {
		return nil, err
	}
	looks := make(map[K]payeeLook, len(owners))
	for id, owner := range owners {
		if owner.key != "" {
			looks[id] = payeeLook{name: profiles[owner].name, logo: logoRefFor(profiles[owner].domain, found)}
		}
	}
	return looks, nil
}

// LoadEventPayeeMerges is the batch loader for an event's payee merge: for an event whose
// payee was merged into another payee it returns that payee's key, name and the source of
// the merge; for every other event the entry is nil. Every requested ID has an entry. It
// reads as the System and returns ErrSystemNotBound when none is bound. The args are
// unused.
func LoadEventPayeeMerges(ctx context.Context, eventIDs []golem.UUID, _ PayeeFieldArgs) (map[golem.UUID]*PayeeMerge, error) {
	merges := make(map[golem.UUID]*PayeeMerge, len(eventIDs))
	for _, id := range eventIDs {
		merges[id] = nil
	}
	if len(eventIDs) == 0 {
		return merges, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	faces, err := eventFacesByID(ctx, system, eventIDs)
	if err != nil {
		return nil, err
	}
	merged := map[golem.UUID]payeeOwner{}
	bankNames := map[golem.UUID]string{}
	for _, face := range faces {
		if own := ledger.PayeeKeyOf(face.record); own != "" && face.payeeKey != "" && own != face.payeeKey {
			merged[face.eventID] = payeeOwner{userID: face.userID, key: own}
			bankNames[face.eventID] = face.bankName()
		}
	}
	sources, err := aliasSourcesOf(ctx, system, merged)
	if err != nil {
		return nil, err
	}
	looks, err := payeeLooksOf(ctx, system, merged)
	if err != nil {
		return nil, err
	}
	for eventID, owner := range merged {
		merges[eventID] = &PayeeMerge{PayeeKey: owner.key, Name: looks[eventID].nameOr(bankNames[eventID]), Source: sources[owner]}
	}
	return merges, nil
}

func aliasSourcesOf(ctx context.Context, system System[Principal], owners map[golem.UUID]payeeOwner) (map[payeeOwner]AliasSource, error) {
	keysByUser := make(map[golem.UUID][]string)
	for _, owner := range owners {
		keysByUser[owner.userID] = append(keysByUser[owner.userID], owner.key)
	}
	sources := make(map[payeeOwner]AliasSource)
	for userID, keys := range keysByUser {
		rows, err := system.PayeeRules.FindMany(ctx,
			PayeeRules.Where(golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.PayeeKey.In(keys...))),
			PayeeRules.Select(PayeeRules.PayeeKey, PayeeRules.SameAsSource))
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			fields := rowFields[PayeeRule]{row: row}
			key := required(&fields, PayeeRules.PayeeKey)
			source := required(&fields, PayeeRules.SameAsSource)
			if fields.err != nil {
				return nil, fields.err
			}
			sources[payeeOwner{userID: userID, key: key}] = source
		}
	}
	return sources, nil
}

func eventOwners(faces []eventFace) map[golem.UUID]payeeOwner {
	owners := make(map[golem.UUID]payeeOwner, len(faces))
	for _, face := range faces {
		owners[face.eventID] = face.owner()
	}
	return owners
}
