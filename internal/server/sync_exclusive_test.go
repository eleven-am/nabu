package server

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
)

const overlapWindow = 2 * time.Second

type heldBankFetches struct {
	inFlight atomic.Int32
	most     atomic.Int32
	entered  chan struct{}
	release  chan struct{}
	released sync.Once
}

func (held *heldBankFetches) letGo() {
	held.released.Do(func() { close(held.release) })
}

func holdBankFetches(t *testing.T, bank *ebfake.Server) *heldBankFetches {
	held := &heldBankFetches{entered: make(chan struct{}, 4), release: make(chan struct{})}
	t.Cleanup(held.letGo)
	bank.OnCall(ebfake.GetTransactions, func() {
		now := held.inFlight.Add(1)
		for most := held.most.Load(); now > most && !held.most.CompareAndSwap(most, now); most = held.most.Load() {
		}
		held.entered <- struct{}{}
		select {
		case <-held.release:
		case <-time.After(syncSettleLimit):
		}
		held.inFlight.Add(-1)
	})
	return held
}

func (h syncHarness) bankSessionOf(t *testing.T, userID golem.UUID) golem.UUID {
	t.Helper()
	row, found, err := h.app.System().BankSessions.FindFirst(context.Background(),
		store.BankSessions.Where(store.BankSessions.UserID.Eq(userID)), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil || !found {
		t.Fatalf("read bank session: found=%t err=%v", found, err)
	}
	id, _ := golem.Value(row, store.BankSessions.ID).Get()
	return id
}

func (h syncHarness) requestBankSync(t *testing.T, userID golem.UUID) {
	t.Helper()
	ctx := context.Background()
	caller, err := h.app.ForPrincipal(ctx, store.InternalPrincipal(userID, store.ScopeReadWrite))
	if err != nil {
		t.Fatalf("user caller: %v", err)
	}
	if _, err := store.Mutate(ctx, caller, store.RequestSync, store.RequestSyncArgs{BankSessionID: golem.InputValueOf(h.bankSessionOf(t, userID))}); err != nil {
		t.Fatalf("request bank sync: %v", err)
	}
}

func (h syncHarness) awaitFinishedRuns(t *testing.T, userID golem.UUID, want int) {
	t.Helper()
	deadline := time.Now().Add(syncSettleLimit)
	for {
		finished, err := h.app.System().SyncRuns.Count(context.Background(),
			store.SyncRuns.Where(store.SyncRuns.UserID.Eq(userID).And(store.SyncRuns.FinishedAt.IsNotNull())))
		if err != nil {
			t.Fatalf("count finished runs: %v", err)
		}
		if int(finished) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d sync runs finished within %s", finished, want, syncSettleLimit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func awaitSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(syncSettleLimit):
		t.Fatalf("%s never happened within %s", what, syncSettleLimit)
	}
}

func TestProductionQueueNeverRunsAFullAndABankSyncOfOneUserAtOnce(t *testing.T) {
	key, keyPEM := newBankKey(t)
	bank := ebfake.New(t, syncBankAppID, &key.PublicKey)
	bank.SetTransactions("acc-1", ebfake.TransactionPage{})
	bank.SetBalances("acc-1", enablebanking.BalanceEntry{})
	held := holdBankFetches(t, bank)
	harness := runProductionSyncQueue(t, bank.Config().BaseURL, syncQueueSettings{attempts: 1, timeout: time.Minute})
	unbind, err := store.BindSystem(harness.app.System(), harness.app.QueueOperator())
	if err != nil {
		t.Fatalf("bind system: %v", err)
	}
	t.Cleanup(unbind)
	userID := harness.seedUserWithAccount(t, keyPEM, "acc-1")

	if err := store.EnqueueDueSyncs(context.Background(), harness.app.System(), harness.deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}
	awaitSignal(t, held.entered, "the full sync fetching")
	harness.requestBankSync(t, userID)
	select {
	case <-held.entered:
		t.Errorf("the bank sync fetched while the full sync of the same user was still running")
	case <-time.After(overlapWindow):
	}
	held.letGo()
	harness.awaitFinishedRuns(t, userID, 2)

	if most := held.most.Load(); most != 1 {
		t.Errorf("at most %d syncs of one user fetched at once, want 1", most)
	}
}
