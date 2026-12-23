package store

import (
	"context"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	// MaxOpenInvites is the most invites one user can have open at once.
	MaxOpenInvites = 20
	// MaxCategories is the most categories one user can have.
	MaxCategories = 100
	// MaxTabs is the most tabs one user can have.
	MaxTabs = 200
	// BankConnectionCooldown is the shortest time between two bank connections
	// started by the same user.
	BankConnectionCooldown = 30 * time.Second
)

var (
	refuseInviteLimit            = refusal{"INVITE_LIMIT_REACHED", "createInvite", "", fmt.Sprintf("at most %d invites can be open at once; revoke one first", MaxOpenInvites)}.err
	refuseCategoryLimit          = refusal{"CATEGORY_LIMIT_REACHED", createCategoryOperation, "", fmt.Sprintf("at most %d categories are allowed", MaxCategories)}.err
	refuseTabLimit               = refusal{"TAB_LIMIT_REACHED", createTabOperation, "", fmt.Sprintf("at most %d tabs are allowed", MaxTabs)}.err
	refuseBankConnectionCooldown = refusal{"BANK_CONNECTION_COOLDOWN", startBankConnectionOperation, "", "a bank connection was started a moment ago; try again shortly"}.err
)

// lockUserQuota takes the transaction's lock for one user's quota on a resource
// so that concurrent checks and creations of that resource queue up.
func lockUserQuota(ctx context.Context, tx *CallerTx[Principal], resource string, userID golem.UUID) error {
	return tx.LockKeys(ctx, golem.MustLockKey(resource, userID.String()))
}

// requireInviteSlot refuses with INVITE_LIMIT_REACHED when the user already has
// MaxOpenInvites open invites at now. It holds the user's invite quota lock for
// the rest of the transaction.
func requireInviteSlot(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, now time.Time) error {
	if err := lockUserQuota(ctx, tx, "open-invites", userID); err != nil {
		return err
	}
	open, err := tx.Invites.Count(ctx, Invites.Where(Invites.CreatedBy.Eq(userID).And(openInvites(now))))
	if err != nil {
		return err
	}
	if open >= MaxOpenInvites {
		return refuseInviteLimit(nil)
	}
	return nil
}

// requireCategorySlot refuses with CATEGORY_LIMIT_REACHED when the user already
// has MaxCategories categories.
func requireCategorySlot(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
	existing, err := tx.Categories.Count(ctx, Categories.Where(Categories.UserID.Eq(userID)))
	if err != nil {
		return err
	}
	if existing >= MaxCategories {
		return refuseCategoryLimit(nil)
	}
	return nil
}

// requireTabSlot refuses with TAB_LIMIT_REACHED when the user already has MaxTabs
// tabs. It holds the user's tab quota lock for the rest of the transaction.
func requireTabSlot(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
	if err := lockUserQuota(ctx, tx, "tabs", userID); err != nil {
		return err
	}
	existing, err := tx.Tabs.Count(ctx, Tabs.Where(Tabs.UserID.Eq(userID)))
	if err != nil {
		return err
	}
	if existing >= MaxTabs {
		return refuseTabLimit(nil)
	}
	return nil
}

// requireBankConnectionCooldownElapsed refuses with BANK_CONNECTION_COOLDOWN when
// the user has a pending connection started less than BankConnectionCooldown
// before now. It holds the user's bank connection lock for the rest of the
// transaction.
func requireBankConnectionCooldownElapsed(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, now time.Time) error {
	if err := lockUserQuota(ctx, tx, "bank-connections", userID); err != nil {
		return err
	}
	startedWithinCooldown := PendingConnections.UserID.Eq(userID).And(PendingConnections.ExpiresAt.GT(now.Add(pendingConnectionLifetime - BankConnectionCooldown)))
	recent, err := SystemEscape(tx).PendingConnections.Count(ctx, PendingConnections.Where(startedWithinCooldown))
	if err != nil {
		return err
	}
	if recent > 0 {
		return refuseBankConnectionCooldown(nil)
	}
	return nil
}
