package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func MovePayeeIdentityNow(ctx context.Context, system System[Principal], userID golem.UUID, from, to string) (bool, error) {
	var moved bool
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		identities, err := payeeIdentitiesOf(ctx, tx.PayeeIdentities, userID, []string{from})
		if err != nil {
			return err
		}
		moved, err = movePayeeIdentity(ctx, tx, userID, from, to, identities[from])
		return err
	})
	return moved, err
}
