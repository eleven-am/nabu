package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

const (
	payeeConflictRetries = 3
	payeeUserPageSize    = 500
)

type payeeEnqueuer interface {
	Enqueue(ctx context.Context, pending queue.Pending) (queue.JobID, error)
}

func EnqueuePayeeIdentification(ctx context.Context, tx payeeEnqueuer, userID golem.UUID) error {
	deps, err := installed()
	if err != nil {
		return err
	}
	return enqueuePayeeIdentification(ctx, tx, deps, userID)
}

func enqueuePayeeIdentification(ctx context.Context, tx payeeEnqueuer, deps Dependencies, userID golem.UUID) error {
	pending, err := deps.PayeeIdentifyJob.New(PayeeIdentifyPayload{UserID: userID.String()})
	if err != nil {
		return err
	}
	_, err = tx.Enqueue(ctx, pending)
	return err
}

func EnqueuePayeeIdentificationForEveryUser(ctx context.Context, system System[Principal], deps Dependencies) error {
	users, err := allUserIDs(ctx, system)
	if err != nil {
		return err
	}
	var failures []error
	for _, userID := range users {
		err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
			return enqueuePayeeIdentification(ctx, tx, deps, userID)
		}, golem.RetryConflicts(payeeConflictRetries))
		if err != nil {
			failures = append(failures, fmt.Errorf("schedule payee identification for user %s: %w", userID, err))
		}
	}
	return errors.Join(failures...)
}

func usersToIdentifyAfterKeySaved(ctx context.Context, sealedKey []byte) ([]golem.UUID, error) {
	if len(sealedKey) == 0 {
		return nil, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	return allUserIDs(ctx, system)
}

func enqueuePayeeIdentifications(ctx context.Context, tx payeeEnqueuer, deps Dependencies, users []golem.UUID) error {
	for _, userID := range users {
		if err := enqueuePayeeIdentification(ctx, tx, deps, userID); err != nil {
			return err
		}
	}
	return nil
}

func RunPayeeIdentification(ctx context.Context, system System[Principal], deps Dependencies, job queue.Job[PayeeIdentifyPayload]) error {
	userID, err := golem.ParseUUID(job.Payload.UserID)
	if err != nil {
		return queue.Terminal(fmt.Errorf("payee identification payload has an invalid user id: %w", err))
	}
	payees, settled, err := recordBankPayees(ctx, system, userID)
	if err != nil {
		return err
	}
	descriptor, descriptorErr := identifyWithDescriptor(ctx, system, deps, userID, payees)
	logos, logoErr := findPayeeLogos(ctx, system, deps, userID, payees)
	pending := descriptor.pending || logos.pending
	var failures []error
	if settled || descriptor.identified || logos.identified {
		_, err = mergePayeesAndRegroup(ctx, system, userID, leavePayeeKeyChanges)
		failures = append(failures, err)
	}
	if pending {
		failures = append(failures, system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
			return enqueuePayeeIdentification(ctx, tx, deps, userID)
		}, golem.RetryConflicts(payeeConflictRetries)))
	}
	for _, err := range []error{descriptorErr, logoErr} {
		if !pending || !providerKeyRejected(err) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

type providerRun struct {
	pending    bool
	identified bool
}

func findPayeeLogos(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID, payees businessPayees) (providerRun, error) {
	client, configured, err := openLogoClient(ctx, system, deps)
	if err != nil || !configured {
		return providerRun{}, err
	}
	search, err := searchPayeeDomains(ctx, system, deps, client, userID, payees)
	if err != nil {
		return search, err
	}
	imagesPending, err := refreshPayeeLogoImages(ctx, system, deps, client, userID)
	return providerRun{pending: search.pending || imagesPending, identified: search.identified}, err
}

func allUserIDs(ctx context.Context, system System[Principal]) ([]golem.UUID, error) {
	return readAllPages(
		payeeUserPageSize,
		func(after []golem.ReadOption[User]) ([]golem.UUID, error) {
			page, err := system.Users.FindMany(ctx, append([]golem.ReadOption[User]{
				Users.Where(golem.All[User]()),
				Users.OrderBy(Users.ID.Asc()),
				Users.Take(payeeUserPageSize),
				Users.Select(Users.ID),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			ids := make([]golem.UUID, len(page))
			for i, row := range page {
				id, ok := golem.Value(row, Users.ID).Get()
				if !ok {
					return nil, errIncompleteRow
				}
				ids[i] = id
			}
			return ids, nil
		},
		idItself,
		Users.ByID.Value,
	)
}
