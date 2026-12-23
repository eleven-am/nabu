package store

import (
	"context"
	"math"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/descriptorapi"
)

const (
	descriptorSettingsQueryOperation        = "descriptorSettings"
	updateDescriptorSettingsOperation       = "updateDescriptorSettings"
	descriptorSettingsID              int32 = 1
	descriptorHealthTimeout                 = 3 * time.Second
)

var (
	descriptorKeyOwner = []byte("descriptor-settings")

	refuseInvalidDescriptorAPIKey = refusal{"INVALID_API_KEY", updateDescriptorSettingsOperation, "apiKey", "apiKey must be 1 to 200 characters, or null to remove the key"}.err
)

// ViewDescriptorSettings returns whether the payee descriptor provider key is set and,
// when it is, its health (healthy, rejected, unreachable or unreadable) and the remaining
// lookups, checked live against the provider with a 3 second timeout. Administrators only
// (a not-granted error otherwise). With no stored key it returns an empty, unconfigured
// view. It returns ErrDependenciesNotInstalled before the store is set up and
// errIncompleteRow for a row without the key column. It writes nothing.
func ViewDescriptorSettings(ctx context.Context, caller *Caller[Principal], _ DescriptorSettingsArgs) (DescriptorSettingsView, error) {
	if err := requireAdmin(ctx, descriptorSettingsQueryOperation); err != nil {
		return DescriptorSettingsView{}, err
	}
	deps, err := installed()
	if err != nil {
		return DescriptorSettingsView{}, err
	}
	row, found, err := caller.DescriptorSettingses.FindFirst(ctx, DescriptorSettingses.Select(DescriptorSettingses.SealedAPIKey))
	if err != nil || !found {
		return DescriptorSettingsView{}, err
	}
	sealed, ok := golem.Value(row, DescriptorSettingses.SealedAPIKey).Get()
	if !ok {
		return DescriptorSettingsView{}, errIncompleteRow
	}
	return descriptorSettingsView(ctx, deps, sealed), nil
}

// UpdateDescriptorSettings stores args.APIKey, sealed, as the single descriptor settings
// row, or removes the key when it is null, and returns the new view with a live health
// check. Administrators on a browser session only (not-granted errors otherwise); an
// empty or over-long key is refused as INVALID_API_KEY. When a key is saved, one payee
// identification job is queued for every user in the same transaction as the row, so
// every user's payees are looked up again.
func UpdateDescriptorSettings(ctx context.Context, caller *Caller[Principal], args UpdateDescriptorSettingsArgs) (DescriptorSettingsView, error) {
	if err := requireAdmin(ctx, updateDescriptorSettingsOperation); err != nil {
		return DescriptorSettingsView{}, err
	}
	if err := requireBrowserSession(ctx, updateDescriptorSettingsOperation); err != nil {
		return DescriptorSettingsView{}, err
	}
	deps, err := installed()
	if err != nil {
		return DescriptorSettingsView{}, err
	}
	sealed, err := sealedSettingsKey(deps, args.APIKey, descriptorKeyOwner, refuseInvalidDescriptorAPIKey)
	if err != nil {
		return DescriptorSettingsView{}, err
	}
	users, err := usersToIdentifyAfterKeySaved(ctx, sealed)
	if err != nil {
		return DescriptorSettingsView{}, err
	}
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		_, err := tx.DescriptorSettingses.Upsert(ctx, DescriptorSettingses.ByID.Value(descriptorSettingsID),
			DescriptorSettingses.Create(DescriptorSettingses.ID.Create(descriptorSettingsID), DescriptorSettingses.SealedAPIKey.Create(sealed)),
			DescriptorSettingses.Update(DescriptorSettingses.SealedAPIKey.Set(sealed)),
		)
		if err != nil {
			return err
		}
		return enqueuePayeeIdentifications(ctx, tx, deps, users)
	}, golem.RetryConflicts(payeeConflictRetries))
	if err != nil {
		return DescriptorSettingsView{}, err
	}
	return descriptorSettingsView(ctx, deps, sealed), nil
}

func descriptorSettingsView(ctx context.Context, deps Dependencies, sealed []byte) DescriptorSettingsView {
	if len(sealed) == 0 {
		return DescriptorSettingsView{}
	}
	key, opened, err := openSettingsKey(deps, sealed, descriptorKeyOwner)
	if err != nil || !opened {
		return configuredDescriptor(DescriptorKeyUnreadable, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, descriptorHealthTimeout)
	defer cancel()
	remaining, err := descriptorapi.New(deps.Descriptor, key).Remaining(ctx)
	if providerKeyRejected(err) {
		return configuredDescriptor(DescriptorKeyRejected, nil)
	}
	if err != nil {
		return configuredDescriptor(DescriptorUnreachable, nil)
	}
	lookups := int32(min(remaining, math.MaxInt32))
	return configuredDescriptor(DescriptorHealthy, &lookups)
}

func configuredDescriptor(health DescriptorHealth, remainingLookups *int32) DescriptorSettingsView {
	return DescriptorSettingsView{Configured: true, Health: &health, RemainingLookups: remainingLookups}
}
