package store

import (
	"context"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	MaxOpenInvites         = 20
	MaxCategories          = 100
	MaxTabs                = 200
	BankConnectionCooldown = 30 * time.Second
)

var (
	refuseInviteLimit            = refusal{"INVITE_LIMIT_REACHED", "createInvite", "", fmt.Sprintf("at most %d invites can be open at once; revoke one first", MaxOpenInvites)}.err
	refuseCategoryLimit          = refusal{"CATEGORY_LIMIT_REACHED", createCategoryOperation, "", fmt.Sprintf("at most %d categories are allowed", MaxCategories)}.err
	refuseTabLimit               = refusal{"TAB_LIMIT_REACHED", createTabOperation, "", fmt.Sprintf("at most %d tabs are allowed", MaxTabs)}.err
	refuseBankConnectionCooldown = refusal{"BANK_CONNECTION_COOLDOWN", startBankConnectionOperation, "", "a bank connection was started a moment ago; try again shortly"}.err
)

func lockUserQuota(ctx context.Context, tx *CallerTx[Principal], resource string, userID golem.UUID) error {
	return tx.LockKeys(ctx, golem.MustLockKey(resource, userID.String()))
}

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
