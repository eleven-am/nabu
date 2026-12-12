package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func setCredentials(ctx context.Context, caller *store.Caller[store.Principal], appID string, privateKeyPEM []byte) (golem.Row[store.BankingCredential], error) {
	return store.Mutate(ctx, caller, store.SetBankingCredentials, store.SetBankingCredentialsArgs{AppID: appID, PrivateKeyPEM: string(privateKeyPEM)})
}

func credentialRowsOf(t *testing.T, env *storetest.Env) []golem.Row[store.BankingCredential] {
	t.Helper()
	rows, err := env.System.BankingCredentials.FindMany(context.Background(),
		store.BankingCredentials.Where(golem.All[store.BankingCredential]()),
		store.BankingCredentials.Select(store.BankingCredentials.AppID, store.BankingCredentials.SealedPrivateKey),
	)
	if err != nil {
		t.Fatalf("read credentials: %v", err)
	}
	return rows
}

func refusalOf(t *testing.T, err error) *golem.Error {
	t.Helper()
	var refused *golem.Error
	if !errors.As(err, &refused) {
		t.Fatalf("error %v is not a golem error", err)
	}
	return refused
}

func TestSetBankingCredentialsReturnsAppIDOfStoredRow(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)

	row, err := setCredentials(ctx, env.Caller(t, alice, store.ScopeReadWrite), storetest.BankAppID, env.BankKeyPEM)
	if err != nil {
		t.Fatalf("set credentials: %v", err)
	}

	if appID, ok := golem.Value(row, store.BankingCredentials.AppID).Get(); !ok || appID != storetest.BankAppID {
		t.Fatalf("returned app id %q (present %v), want %q", appID, ok, storetest.BankAppID)
	}
}

func rawSealedPrivateKey(t *testing.T, databasePath string) []byte {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+databasePath+"?mode=ro")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	var stored []byte
	if err = raw.QueryRow(`SELECT "sealed_private_key" FROM "banking_credentials"`).Scan(&stored); err != nil {
		t.Fatalf("read raw sealed key: %v", err)
	}
	return stored
}

func TestStoredPrivateKeyIsSealed(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	if _, err := setCredentials(ctx, env.Caller(t, alice, store.ScopeReadWrite), storetest.BankAppID, env.BankKeyPEM); err != nil {
		t.Fatalf("set credentials: %v", err)
	}

	stored := rawSealedPrivateKey(t, env.DatabasePath)
	if bytes.Contains(stored, []byte("PRIVATE KEY")) || bytes.Equal(stored, env.BankKeyPEM) {
		t.Fatal("stored private key column holds the PEM in clear")
	}
	opened, err := env.Deps.Sealer.Open(stored, []byte("banking-credential"))
	if err != nil || !bytes.Equal(opened, env.BankKeyPEM) {
		t.Fatalf("stored key does not open to the submitted PEM: %v", err)
	}
}

func TestSetBankingCredentialsReplacesTheExistingRow(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	if _, err := setCredentials(ctx, caller, "first-app", env.BankKeyPEM); err != nil {
		t.Fatalf("first set: %v", err)
	}

	if _, err := setCredentials(ctx, caller, storetest.BankAppID, env.BankKeyPEM); err != nil {
		t.Fatalf("second set: %v", err)
	}

	rows := credentialRowsOf(t, env)
	if len(rows) != 1 {
		t.Fatalf("%d credential rows after replacement, want 1", len(rows))
	}
	if appID, _ := golem.Value(rows[0], store.BankingCredentials.AppID).Get(); appID != storetest.BankAppID {
		t.Fatalf("app id %q after replacement, want %q", appID, storetest.BankAppID)
	}
}

func TestSetBankingCredentialsRefusesMalformedPEMWithoutParserText(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)

	_, err := setCredentials(ctx, env.Caller(t, alice, store.ScopeReadWrite), storetest.BankAppID, []byte("not a key"))

	refused := refusalOf(t, err)
	if refused.Code != golem.CodeBadUserInput || refused.Reason != "INVALID_PRIVATE_KEY" {
		t.Fatalf("refusal %s/%s, want BAD_USER_INPUT/INVALID_PRIVATE_KEY", refused.Code, refused.Reason)
	}
	if refused.Message != "privateKeyPem must be a PEM encoded RSA private key" {
		t.Fatalf("refusal message %q is not the fixed message", refused.Message)
	}
	if rows := credentialRowsOf(t, env); len(rows) != 0 {
		t.Fatalf("%d credential rows stored for a refused key", len(rows))
	}
}

func TestSetBankingCredentialsRefusesBlankAppID(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)

	_, err := setCredentials(ctx, env.Caller(t, alice, store.ScopeReadWrite), "   ", env.BankKeyPEM)

	if refused := refusalOf(t, err); refused.Reason != "INVALID_APP_ID" {
		t.Fatalf("refusal reason %s, want INVALID_APP_ID", refused.Reason)
	}
}

func TestSetBankingCredentialsNeedsAReadWriteCredential(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	callers := map[string]*store.Caller[store.Principal]{
		"read scope": env.Caller(t, alice, store.ScopeRead),
		"anonymous":  env.Anonymous(t),
	}

	for name, caller := range callers {
		t.Run(name, func(t *testing.T) {
			if _, err := setCredentials(ctx, caller, storetest.BankAppID, env.BankKeyPEM); err == nil {
				t.Fatal("credentials were stored without a read_write credential")
			}
			if rows := credentialRowsOf(t, env); len(rows) != 0 {
				t.Fatalf("%d credential rows stored", len(rows))
			}
		})
	}
}

func TestSetBankingCredentialsChecksScopeBeforeValidatingArguments(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)

	_, err := setCredentials(context.Background(), env.Caller(t, alice, store.ScopeRead), "   ", env.BankKeyPEM)

	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("error = %v, want FORBIDDEN", err)
	}
}

func TestMemberIsRefusedSettingBankingCredentials(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)

	_, err := setCredentials(context.Background(), env.Caller(t, member, store.ScopeReadWrite), storetest.BankAppID, env.BankKeyPEM)

	if err == nil {
		t.Fatal("a member stored the banking credential")
	}
	if rows := credentialRowsOf(t, env); len(rows) != 0 {
		t.Fatalf("%d credential rows stored by a member", len(rows))
	}
}

func TestMemberIsRefusedBeforeTheCredentialIsValidated(t *testing.T) {
	env := storetest.New(t)
	member := env.AddUser(t, "member", store.RoleMember)

	_, err := setCredentials(context.Background(), env.Caller(t, member, store.ScopeReadWrite), storetest.BankAppID, []byte("not a private key"))

	if !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("member with an invalid key got %v, want FORBIDDEN before validation", err)
	}
}

func TestOnlyAnAdminReadsTheBankingCredential(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.ConfigureBanking(t)
	member := env.AddUser(t, "member", store.RoleMember)
	read := func(user storetest.TestUser) ([]golem.Row[store.BankingCredential], error) {
		return env.Caller(t, user, store.ScopeRead).BankingCredentials.FindMany(ctx,
			store.BankingCredentials.Where(golem.All[store.BankingCredential]()),
			store.BankingCredentials.Select(store.BankingCredentials.AppID))
	}

	if rows, err := read(admin); err != nil || len(rows) != 1 {
		t.Fatalf("admin reads %d credential rows with error %v, want 1", len(rows), err)
	}
	if _, err := read(member); !errors.Is(err, golem.CodeForbidden) {
		t.Fatalf("member read error = %v, want FORBIDDEN", err)
	}
}
