package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type jobRecorder struct {
	app  *store.App[store.Principal]
	jobs []queue.JobID
}

func (r *jobRecorder) Enqueue(ctx context.Context, pending queue.Pending) (queue.JobID, error) {
	id, err := r.app.Enqueue(ctx, pending)
	r.jobs = append(r.jobs, id)
	return id, err
}

func requireEachEnqueueIsItsOwnJob(t *testing.T, what string, enqueue func(context.Context, *jobRecorder, golem.UUID) error) {
	t.Helper()
	env := storetest.New(t)
	owner := env.AddUser(t, "alice", store.RoleMember)
	recorder := &jobRecorder{app: env.App}
	for range 2 {
		if err := enqueue(context.Background(), recorder, owner.ID); err != nil {
			t.Fatalf("enqueue %s: %v", what, err)
		}
	}
	if len(recorder.jobs) != 2 || recorder.jobs[0] == recorder.jobs[1] {
		t.Fatalf("two %s requests for one user gave jobs %v; a second request must not join the first, or changes made while it runs go unprocessed", what, recorder.jobs)
	}
}

func TestEveryRegroupRequestIsItsOwnJob(t *testing.T) {
	requireEachEnqueueIsItsOwnJob(t, "regroup", func(ctx context.Context, recorder *jobRecorder, userID golem.UUID) error {
		return store.EnqueueRegroup(ctx, recorder, userID)
	})
}

func TestEveryPayeeIdentificationRequestIsItsOwnJob(t *testing.T) {
	requireEachEnqueueIsItsOwnJob(t, "payee identification", func(ctx context.Context, recorder *jobRecorder, userID golem.UUID) error {
		return store.EnqueuePayeeIdentification(ctx, recorder, userID)
	})
}
