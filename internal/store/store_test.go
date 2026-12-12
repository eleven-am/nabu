package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestMain(m *testing.M) {
	os.Exit(storetest.Run(m))
}

func TestHarnessOpensMigratedApp(t *testing.T) {
	env := storetest.New(t)
	users, err := env.System.Users.FindMany(context.Background(), store.Users.Where(golem.All[store.User]()))
	if err != nil {
		t.Fatalf("read users on a migrated database: %v", err)
	}
	if len(users) != 0 {
		t.Fatalf("fresh database has %d users, want 0", len(users))
	}
}

func TestInstallRefusesSecondInstallation(t *testing.T) {
	env := storetest.New(t)
	if _, err := store.Install(env.Deps); err == nil {
		t.Fatal("second Install succeeded")
	}
}

func TestSecretColumnsAreRefusedToCallers(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	addKey(t, env, alice, "alice-key", "hash-a")
	caller := env.Caller(t, alice, store.ScopeRead)

	if _, err := caller.ApiKeys.FindMany(ctx, store.ApiKeys.Where(golem.All[store.ApiKey]()), store.ApiKeys.Select(store.ApiKeys.KeyHash)); err == nil {
		t.Fatal("key hash is readable by its owner")
	}
	if _, err := caller.Users.FindMany(ctx, store.Users.Where(golem.All[store.User]()), store.Users.Select(store.Users.PasswordHash)); err == nil {
		t.Fatal("password hash is readable by its owner")
	}
	if _, err := caller.Users.FindMany(ctx, store.Users.Where(golem.All[store.User]()), store.Users.Select(store.Users.Username)); err != nil {
		t.Fatalf("own username is not readable: %v", err)
	}
}

func TestCallersCannotWriteRowsOutsideAnOperation(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeReadWrite)

	_, err := caller.ApiKeys.Create(context.Background(), store.ApiKeys.Create(
		store.ApiKeys.UserID.Create(alice.ID),
		store.ApiKeys.Name.Create("direct"),
		store.ApiKeys.Scope.Create(store.ScopeReadWrite),
		store.ApiKeys.KeyHash.Create("direct-hash"),
		store.ApiKeys.Prefix.Create("nbu_direct"),
		store.ApiKeys.ExpiresAt.Create(env.Clock.Now().Add(time.Hour)),
	))
	if err == nil {
		t.Fatal("a caller created an api key without going through its operation")
	}
}

func TestBankClientOpensTheSealedKeyAndSignsRequests(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	env.ConfigureBanking(t)
	row, found, err := env.System.BankingCredentials.FindFirst(ctx, store.BankingCredentials.Where(golem.All[store.BankingCredential]()),
		store.BankingCredentials.Select(store.BankingCredentials.AppID, store.BankingCredentials.SealedPrivateKey))
	if err != nil || !found {
		t.Fatalf("read credential: found %v, err %v", found, err)
	}
	env.Bank.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR"})

	client, err := env.Deps.BankClient(row)
	if err != nil {
		t.Fatal(err)
	}
	banks, err := client.ListASPSPs(ctx, "FR")
	if err != nil || len(banks) != 1 || banks[0].Name != "Boursorama" {
		t.Fatalf("banks %v, error %v", banks, err)
	}
}

func TestBankCatalogueClientUsesTheSeparateEndpoint(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t, storetest.WithSeparateBankCatalogue())
	env.ConfigureBanking(t)
	row, found, err := env.System.BankingCredentials.FindFirst(ctx, store.BankingCredentials.Where(golem.All[store.BankingCredential]()),
		store.BankingCredentials.Select(store.BankingCredentials.AppID, store.BankingCredentials.SealedPrivateKey))
	if err != nil || !found {
		t.Fatalf("read credential: found %v, err %v", found, err)
	}
	env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "American Express", Country: "FR"})

	client, err := env.Deps.BankCatalogueClient(row)
	if err != nil {
		t.Fatal(err)
	}
	banks, err := client.ListASPSPs(ctx, "FR")
	if err != nil || len(banks) != 1 || banks[0].Name != "American Express" {
		t.Fatalf("banks %v, error %v", banks, err)
	}
	if calls := env.Bank.Calls(ebfake.ListASPSPs); calls != 0 {
		t.Fatalf("account endpoint received %d catalogue calls", calls)
	}
}

func addKey(t *testing.T, env *storetest.Env, owner storetest.TestUser, name, hash string) {
	t.Helper()
	_, err := env.System.ApiKeys.Create(context.Background(), store.ApiKeys.Create(
		store.ApiKeys.UserID.Create(owner.ID),
		store.ApiKeys.Name.Create(name),
		store.ApiKeys.Scope.Create(store.ScopeRead),
		store.ApiKeys.KeyHash.Create(hash),
		store.ApiKeys.Prefix.Create("nbu_"+name[:3]),
		store.ApiKeys.ExpiresAt.Create(env.Clock.Now().Add(24*time.Hour)),
	))
	if err != nil {
		t.Fatalf("create key %s: %v", name, err)
	}
}

func TestHarnessQueueDeliversRegisteredJobs(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	pending, err := env.Deps.NotifyJob.New(store.NotifyPayload{Title: "hello", Message: "world"})
	if err != nil {
		t.Fatal(err)
	}
	err = env.System.Transaction(ctx, func(tx *store.SystemTx[store.Principal]) error {
		_, err := tx.Enqueue(ctx, pending)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	env.StartWorker(t)

	deadline := time.Now().Add(10 * time.Second)
	for len(env.Notices()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("notify job was not delivered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	notices := env.Notices()
	if len(notices) != 1 || notices[0] != (storetest.Notice{Title: "hello", Message: "world"}) {
		t.Fatalf("delivered %+v, want exactly one hello/world notice", notices)
	}
}
