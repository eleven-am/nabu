package store_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/events"
	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/observe"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const balanceOpenRaceTimeout = 15 * time.Second

type balanceOpening struct {
	armed     atomic.Bool
	members   atomic.Int32
	joined    chan struct{}
	resume    chan struct{}
	evaluated chan struct{}
	once      sync.Once
}

func (opening *balanceOpening) ObserveGolem(_ context.Context, observation observe.Observation) {
	if !opening.armed.Load() {
		return
	}
	switch observation.Operation() {
	case observe.OperationSubscriptionMembership:
		if opening.members.Add(1) == 2 {
			close(opening.joined)
			<-opening.resume
		}
	case observe.OperationSubscriptionSuppression:
		if observation.ModelID() == store.GolemGeneratedBalanceDescriptor.Metadata().ModelID() {
			opening.once.Do(func() { close(opening.evaluated) })
		}
	}
}

func TestBalanceChangeDuringOpenEndsWithResync(t *testing.T) {
	opening := &balanceOpening{joined: make(chan struct{}), resume: make(chan struct{}), evaluated: make(chan struct{})}
	env := storetest.New(t, storetest.WithObserver(opening))
	user := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, user)
	publishEvents(t, env)
	caller := env.Caller(t, user, store.ScopeRead)
	ctx, cancel := context.WithTimeout(t.Context(), balanceOpenRaceTimeout)
	defer cancel()
	resume := sync.OnceFunc(func() { close(opening.resume) })
	defer resume()
	type result struct {
		stream golem.InvalidationStream
		err    error
	}
	opened := make(chan result, 1)
	go func() {
		opening.armed.Store(true)
		stream, err := store.OpenBalanceTrendInvalidations(ctx, caller)
		opened <- result{stream, err}
	}()
	select {
	case <-opening.joined:
	case early := <-opened:
		t.Fatalf("open returned before both dependencies joined: %v", early.err)
	case <-ctx.Done():
		t.Fatal("balance trend did not subscribe to both dependencies")
	}
	recordBalance(t, ledger, "120.00")
	select {
	case <-opening.evaluated:
	case <-ctx.Done():
		t.Fatal("balance change was not evaluated during open")
	}
	resume()
	select {
	case outcome := <-opened:
		if outcome.err != nil {
			t.Fatalf("balance change refused open: %v", outcome.err)
		}
		defer outcome.stream.Close()
		err := outcome.stream.Wait(ctx)
		code, _ := events.CodeOf(err)
		reason, _ := events.ReasonOf(err)
		if code != events.CodeSubscriptionResync || reason != events.ReasonDependencyChanged {
			t.Fatalf("balance change ended stream with %v (%s), want RESYNC/DEPENDENCY_CHANGED", err, reason)
		}
	case <-ctx.Done():
		t.Fatal("balance trend open did not return")
	}
}
