package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	syncBankAppID    = "sync-app"
	syncSettleLimit  = 20 * time.Second
	syncAttemptLimit = time.Second
)

type syncHarness struct {
	app  *store.App[store.Principal]
	deps store.Dependencies
}

type syncQueueSettings struct {
	attempts int
	timeout  time.Duration
}

func runProductionSyncQueue(t *testing.T, bankURL string, settings syncQueueSettings) syncHarness {
	t.Helper()
	log := newLogger(&servertest.LogBuffer{})
	cfg := loadConfig(t, servertest.NewEnvironment(t, bankURL))
	p := &process{cfg: cfg, log: log}
	definition := p.syncDefinition(syncJobType)
	definition.MaxAttempts = settings.attempts
	definition.Timeout = settings.timeout
	definition.Backoff = queue.Backoff{Base: 10 * time.Millisecond, Cap: 20 * time.Millisecond}
	jobs := jobTypes{registry: queue.NewRegistry()}
	var err error
	if jobs.sync, err = queue.Register(jobs.registry, definition); err != nil {
		t.Fatalf("register sync job: %v", err)
	}
	if jobs.bankSync, err = queue.Register(jobs.registry, p.syncDefinition(bankSyncJobType)); err != nil {
		t.Fatalf("register bank sync job: %v", err)
	}
	if err = p.registerBackgroundJobs(&jobs); err != nil {
		t.Fatalf("register background jobs: %v", err)
	}
	pushover := notify.NewPushover("http://pushover.test", (&pushoverStub{status: http.StatusOK}).client(), "user", "token")
	if jobs.notify, err = queue.Register(jobs.registry, notifyDefinition(pushover, log)); err != nil {
		t.Fatalf("register notify job: %v", err)
	}
	if p.deps, err = newDependencies(cfg, jobs, log); err != nil {
		t.Fatalf("build dependencies: %v", err)
	}
	release, err := store.Install(p.deps)
	if err != nil {
		t.Fatalf("install dependencies: %v", err)
	}
	t.Cleanup(release)
	p.app = openApp(t, jobs, log)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = p.app.RunQueueWorker(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
	return syncHarness{app: p.app, deps: p.deps}
}

func newBankKey(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate bank key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal bank key: %v", err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func (h syncHarness) configureBanking(t *testing.T, keyPEM []byte, passwordHash string) {
	t.Helper()
	ctx := context.Background()
	adminRow, err := h.app.System().Users.Create(ctx, store.Users.Create(
		store.Users.Username.Create("banking-admin"),
		store.Users.System().PasswordHash.Create(passwordHash),
		store.Users.System().Role.Create(store.RoleAdmin),
	), store.Users.Select(store.Users.ID))
	if err != nil {
		t.Fatalf("create banking admin: %v", err)
	}
	adminID, _ := golem.Value(adminRow, store.Users.ID).Get()
	caller, err := h.app.ForPrincipal(ctx, store.InternalPrincipal(adminID, store.ScopeReadWrite))
	if err != nil {
		t.Fatalf("banking admin caller: %v", err)
	}
	if _, err := store.Mutate(ctx, caller, store.SetBankingCredentials, store.SetBankingCredentialsArgs{AppID: syncBankAppID, PrivateKeyPEM: string(keyPEM)}); err != nil {
		t.Fatalf("configure banking: %v", err)
	}
}

func (h syncHarness) seedUserWithAccount(t *testing.T, keyPEM []byte, accountUID string) golem.UUID {
	t.Helper()
	ctx := context.Background()
	system := h.app.System()
	hash, err := h.deps.Passwords.Hash("correct horse battery")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	userRow, err := system.Users.Create(ctx, store.Users.Create(
		store.Users.Username.Create("alice"),
		store.Users.System().PasswordHash.Create(hash),
		store.Users.System().Role.Create(store.RoleMember),
	), store.Users.Select(store.Users.ID))
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	userID, _ := golem.Value(userRow, store.Users.ID).Get()
	h.configureBanking(t, keyPEM, hash)
	sessionRow, err := system.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(userID),
		store.BankSessions.ExternalSessionID.Create("session-alice"),
		store.BankSessions.AspspName.Create("Bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(time.Now().Add(30*24*time.Hour)),
	), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(sessionRow, store.BankSessions.ID).Get()
	if _, err := system.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(userID),
		store.Accounts.BankSessionID.Create(sessionID),
		store.Accounts.AccountKey.Create("key-"+accountUID),
		store.Accounts.ExternalID.Create(accountUID),
		store.Accounts.IBAN.Create("FR76"+accountUID),
		store.Accounts.Name.Create("Account "+accountUID),
		store.Accounts.Currency.Create("EUR"),
		store.Accounts.AccountType.Create("CACC"),
	)); err != nil {
		t.Fatalf("create account: %v", err)
	}
	return userID
}

type finishedSyncRun struct {
	status    store.SyncStatus
	errorCode string
}

func (h syncHarness) awaitFinishedRun(t *testing.T, userID golem.UUID) finishedSyncRun {
	t.Helper()
	deadline := time.Now().Add(syncSettleLimit)
	for {
		row, found, err := h.app.System().SyncRuns.FindFirst(context.Background(),
			store.SyncRuns.Where(store.SyncRuns.UserID.Eq(userID).And(store.SyncRuns.FinishedAt.IsNotNull())),
			store.SyncRuns.Select(store.SyncRuns.Status, store.SyncRuns.ErrorCode),
		)
		if err != nil {
			t.Fatalf("read sync run: %v", err)
		}
		if found {
			status, _ := golem.Value(row, store.SyncRuns.Status).Get()
			code, _ := golem.Value(row, store.SyncRuns.ErrorCode).Get()
			return finishedSyncRun{status: status, errorCode: code}
		}
		if time.Now().After(deadline) {
			t.Fatalf("sync run never finished within %s", syncSettleLimit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestProductionQueueMarksRunFailedWhenSyncRetriesAreExhausted(t *testing.T) {
	key, keyPEM := newBankKey(t)
	bank := ebfake.New(t, syncBankAppID, &key.PublicKey)
	bank.SetTransactions("acc-1", ebfake.TransactionPage{})
	bank.SetBalances("acc-1", enablebanking.BalanceEntry{})
	bank.Fail("/accounts/acc-1/transactions", ebfake.Fault{Status: http.StatusServiceUnavailable, Body: "down"})
	harness := runProductionSyncQueue(t, bank.Config().BaseURL, syncQueueSettings{attempts: 2, timeout: time.Minute})
	userID := harness.seedUserWithAccount(t, keyPEM, "acc-1")

	if err := store.EnqueueDueSyncs(context.Background(), harness.app.System(), harness.deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}

	run := harness.awaitFinishedRun(t, userID)
	if run.status != store.SyncFailed || run.errorCode != "attempts_exhausted" {
		t.Fatalf("run ended %s/%q, want failed/attempts_exhausted", run.status, run.errorCode)
	}
	if got := bank.Calls(ebfake.GetTransactions); got != 2 {
		t.Fatalf("bank saw %d transaction fetches, want one per attempt (2)", got)
	}
}

func TestProductionQueueMarksRunFailedWhenTheLastAttemptTimesOut(t *testing.T) {
	_, keyPEM := newBankKey(t)
	stalled := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(stalled.Close)
	harness := runProductionSyncQueue(t, stalled.URL, syncQueueSettings{attempts: 1, timeout: syncAttemptLimit})
	userID := harness.seedUserWithAccount(t, keyPEM, "acc-1")

	if err := store.EnqueueDueSyncs(context.Background(), harness.app.System(), harness.deps); err != nil {
		t.Fatalf("enqueue due syncs: %v", err)
	}

	run := harness.awaitFinishedRun(t, userID)
	if run.status != store.SyncFailed || run.errorCode != "attempts_exhausted" {
		t.Fatalf("run ended %s/%q, want failed/attempts_exhausted", run.status, run.errorCode)
	}
}
