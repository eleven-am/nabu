package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/lexer"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type readableModel struct {
	name          string
	othersSeeRows int
	count         func(context.Context, *store.Caller[store.Principal]) (int, error)
}

func countOf[R any](rows []R, err error) (int, error) {
	return len(rows), err
}

func readableModels() []readableModel {
	return []readableModel{
		{"User", 1, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Users.FindMany(ctx, store.Users.Where(golem.All[store.User]()), store.Users.Select(store.Users.Username)))
		}},
		{"ApiKey", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.ApiKeys.FindMany(ctx, store.ApiKeys.Where(golem.All[store.ApiKey]()), store.ApiKeys.Select(store.ApiKeys.Name)))
		}},
		{"Invite", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Invites.FindMany(ctx, store.Invites.Where(golem.All[store.Invite]()), store.Invites.Select(store.Invites.Email)))
		}},
		{"OAuthGrant", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.OAuthGrants.FindMany(ctx, store.OAuthGrants.Where(golem.All[store.OAuthGrant]()), store.OAuthGrants.Select(store.OAuthGrants.ClientName)))
		}},
		{"BankingCredential", 1, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.BankingCredentials.FindMany(ctx, store.BankingCredentials.Where(golem.All[store.BankingCredential]()), store.BankingCredentials.Select(store.BankingCredentials.AppID)))
		}},
		{"BankSession", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.BankSessions.FindMany(ctx, store.BankSessions.Where(golem.All[store.BankSession]()), store.BankSessions.Select(store.BankSessions.AspspName)))
		}},
		{"Account", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Accounts.FindMany(ctx, store.Accounts.Where(golem.All[store.Account]()), store.Accounts.Select(store.Accounts.Name)))
		}},
		{"Record", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Records.FindMany(ctx, store.Records.Where(golem.All[store.Record]()), store.Records.Select(store.Records.Currency)))
		}},
		{"Event", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Events.FindMany(ctx, store.Events.Where(golem.All[store.Event]()), store.Events.Select(store.Events.Currency)))
		}},
		{"Balance", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Balances.FindMany(ctx, store.Balances.Where(golem.All[store.Balance]()), store.Balances.Select(store.Balances.Currency)))
		}},
		{"SyncRun", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.SyncRuns.FindMany(ctx, store.SyncRuns.Where(golem.All[store.SyncRun]()), store.SyncRuns.Select(store.SyncRuns.ErrorCode)))
		}},
		{"Category", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.Categories.FindMany(ctx, store.Categories.Where(golem.All[store.Category]()), store.Categories.Select(store.Categories.Name)))
		}},
		{"PayeeRule", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.PayeeRules.FindMany(ctx, store.PayeeRules.Where(golem.All[store.PayeeRule]()), store.PayeeRules.Select(store.PayeeRules.PayeeKey)))
		}},
		{"RecurringSeries", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.RecurringSerieses.FindMany(ctx, store.RecurringSerieses.Where(golem.All[store.RecurringSeries]()), store.RecurringSerieses.Select(store.RecurringSerieses.PayeeKey)))
		}},
		{"PayeeIdentity", 0, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.PayeeIdentities.FindMany(ctx, store.PayeeIdentities.Where(golem.All[store.PayeeIdentity]()), store.PayeeIdentities.Select(store.PayeeIdentities.DisplayName)))
		}},
		{"LogoImage", 1, func(ctx context.Context, c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.LogoImages.FindMany(ctx, store.LogoImages.Where(golem.All[store.LogoImage]()), store.LogoImages.Select(store.LogoImages.Domain)))
		}},
	}
}

func TestEveryReadableModelIsolatesUsers(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	bob := env.AddUser(t, "bob", store.RoleAdmin)
	seedOwnedRows(t, env, alice)

	for _, model := range readableModels() {
		t.Run(model.name, func(t *testing.T) {
			owned, err := model.count(ctx, env.Caller(t, alice, store.ScopeRead))
			if err != nil || owned != 1 {
				t.Fatalf("owner sees %d rows, error %v; want 1", owned, err)
			}
			foreign, err := model.count(ctx, env.Caller(t, bob, store.ScopeRead))
			if err != nil || foreign != model.othersSeeRows {
				t.Fatalf("another user sees %d rows, error %v; want %d", foreign, err, model.othersSeeRows)
			}
			if _, err := model.count(ctx, env.Anonymous(t)); err == nil {
				t.Fatal("anonymous caller can read")
			}
		})
	}
}

func TestUsersCannotReadEachOther(t *testing.T) {
	env := storetest.New(t)
	env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)

	rows, err := env.Caller(t, bob, store.ScopeRead).Users.FindMany(context.Background(),
		store.Users.Where(store.Users.Username.Eq("alice")), store.Users.Select(store.Users.Username))
	if err != nil || len(rows) != 0 {
		t.Fatalf("bob reads alice: %d rows, error %v", len(rows), err)
	}
}

func TestInvitesAreForbiddenToMembers(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	member := env.AddUser(t, "member", store.RoleMember)
	seedOwnedRows(t, env, alice)

	_, err := env.Caller(t, member, store.ScopeRead).Invites.FindMany(context.Background(),
		store.Invites.Where(golem.All[store.Invite]()), store.Invites.Select(store.Invites.Email))
	if err == nil {
		t.Fatal("a member can read invites")
	}
}

func TestHiddenModelsAreForbiddenToCallers(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleAdmin)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	all := func(name string, read func() error) {
		t.Run(name, func(t *testing.T) {
			if err := read(); err == nil {
				t.Fatal("caller can read a hidden model")
			}
		})
	}
	all("PendingConnection", func() error {
		_, err := caller.PendingConnections.FindMany(ctx, store.PendingConnections.Where(golem.All[store.PendingConnection]()), store.PendingConnections.Select(store.PendingConnections.State))
		return err
	})
	all("OAuthClient", func() error {
		_, err := caller.OAuthClients.FindMany(ctx, store.OAuthClients.Where(golem.All[store.OAuthClient]()), store.OAuthClients.Select(store.OAuthClients.ClientName))
		return err
	})
	all("OAuthCode", func() error {
		_, err := caller.OAuthCodes.FindMany(ctx, store.OAuthCodes.Where(golem.All[store.OAuthCode]()), store.OAuthCodes.Select(store.OAuthCodes.ClientID))
		return err
	})
	all("DeletedBuiltinCategory", func() error {
		_, err := caller.DeletedBuiltinCategories.FindMany(ctx, store.DeletedBuiltinCategories.Where(golem.All[store.DeletedBuiltinCategory]()), store.DeletedBuiltinCategories.Select(store.DeletedBuiltinCategories.BuiltinKey))
		return err
	})
	all("ReminderLog", func() error {
		_, err := caller.ReminderLogs.FindMany(ctx, store.ReminderLogs.Where(golem.All[store.ReminderLog]()), store.ReminderLogs.Select(store.ReminderLogs.SubjectKey))
		return err
	})
	all("OAuthToken", func() error {
		_, err := caller.OAuthTokens.FindMany(ctx, store.OAuthTokens.Where(golem.All[store.OAuthToken]()), store.OAuthTokens.Select(store.OAuthTokens.Resource))
		return err
	})
}

func TestGraphQLSurfaceExposesNoHiddenModelsOrSecrets(t *testing.T) {
	env := storetest.New(t)
	server, err := env.App.GraphQL(store.GraphQLConfig[store.Principal]{
		PrincipalFromContext: func(context.Context) (store.Principal, bool) { return store.Principal{}, true },
		ReportInternalError:  func(_ context.Context, err error) { t.Errorf("graphql internal error: %v", err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	sdl := strings.ToLower(server.SDL())
	names := graphqlSchemaNames(t, sdl)

	for _, absent := range []string{
		"pendingconnection", "ledgerrevision", "oauthclient", "oauthcode", "oauthtoken",
		"sealedprivatekey", "passwordhash", "keyhash", "codehash", "secrethash", "tokenhash",
		"sealedpassword", "sealedapikey", "reminderlog", "deletedbuiltin",
	} {
		for _, name := range names {
			if strings.Contains(name, absent) {
				t.Errorf("GraphQL schema exposes %q in %q", absent, name)
				break
			}
		}
	}
	for _, present := range []string{"oauthgrants(", "revokeoauthgrant(", "assigncategory(", "resetcategory(", "appid: string!", "read_write", "crdt"} {
		if !strings.Contains(sdl, present) {
			t.Errorf("GraphQL schema lacks %q", present)
		}
	}
}

func graphqlSchemaNames(t *testing.T, sdl string) []string {
	t.Helper()
	scanner := lexer.New(&ast.Source{Input: sdl})
	var names []string
	for {
		token, err := scanner.ReadToken()
		if err != nil {
			t.Fatal(err)
		}
		switch token.Kind {
		case lexer.EOF:
			return names
		case lexer.Name:
			names = append(names, token.Value)
		}
	}
}

func TestAdminOnlySettingsAreForbiddenToMembers(t *testing.T) {
	ctx := context.Background()
	env := storetest.New(t)
	admin := env.AddUser(t, "admin", store.RoleAdmin)
	member := env.AddUser(t, "member", store.RoleMember)
	seedOwnedRows(t, env, admin)

	for name, read := range map[string]func(*store.Caller[store.Principal]) (int, error){
		"LogoSettings": func(c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.LogoSettingses.FindMany(ctx, store.LogoSettingses.Where(golem.All[store.LogoSettings]()), store.LogoSettingses.Select(store.LogoSettingses.UpdatedAt)))
		},
		"DescriptorSettings": func(c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.DescriptorSettingses.FindMany(ctx, store.DescriptorSettingses.Where(golem.All[store.DescriptorSettings]()), store.DescriptorSettingses.Select(store.DescriptorSettingses.UpdatedAt)))
		},
		"MailSettings": func(c *store.Caller[store.Principal]) (int, error) {
			return countOf(c.MailSettingses.FindMany(ctx, store.MailSettingses.Where(golem.All[store.MailSettings]()), store.MailSettingses.Select(store.MailSettingses.Host)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			if rows, err := read(env.Caller(t, admin, store.ScopeRead)); err != nil || rows != 1 {
				t.Fatalf("admin sees %d rows, error %v; want 1", rows, err)
			}
			if _, err := read(env.Caller(t, member, store.ScopeRead)); err == nil {
				t.Fatal("a member can read admin-only settings")
			}
		})
	}
}

func seedOwnedRows(t *testing.T, env *storetest.Env, owner storetest.TestUser) {
	t.Helper()
	ctx := context.Background()
	now := env.Clock.Now()
	date, err := golem.ParseDate("2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	amount, err := golem.ParseDecimal("12.345")
	if err != nil {
		t.Fatal(err)
	}
	sys := env.System
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = sys.ApiKeys.Create(ctx, store.ApiKeys.Create(
		store.ApiKeys.UserID.Create(owner.ID), store.ApiKeys.Name.Create("key"), store.ApiKeys.Scope.Create(store.ScopeRead),
		store.ApiKeys.KeyHash.Create("key-hash"), store.ApiKeys.Prefix.Create("nbu_key"), store.ApiKeys.ExpiresAt.Create(now.Add(time.Hour))))
	must(err)
	_, err = sys.Invites.Create(ctx, store.Invites.Create(
		store.Invites.CreatedBy.Create(owner.ID), store.Invites.CodeHash.Create("invite-hash"), store.Invites.Email.Create("invitee@example.test"),
		store.Invites.ExpiresAt.Create(now.Add(time.Hour))))
	must(err)
	_, err = sys.OAuthGrants.Create(ctx, store.OAuthGrants.Create(
		store.OAuthGrants.UserID.Create(owner.ID), store.OAuthGrants.ClientID.Create("client"), store.OAuthGrants.ClientName.Create("Claude"),
		store.OAuthGrants.Scope.Create(store.ScopeRead)))
	must(err)
	env.ConfigureBanking(t)
	session, err := sys.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create("session-"+owner.Username),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(now.Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	must(err)
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := sys.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(owner.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create("key"),
		store.Accounts.ExternalID.Create("ext"), store.Accounts.IBAN.Create("FR7612345"), store.Accounts.Name.Create("Checking"),
		store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")), store.Accounts.Select(store.Accounts.ID))
	must(err)
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	fetch := store.RecordFetch{Records: fetchedRecords(t, ledgerLine("tx-"+owner.Username, "2026-12-01", "10.00", "DBIT", "Shop", "CARTE 01/12/26 SHOP")), ObservedAt: now}
	_, err = store.IngestRecords(ctx, sys, owner.ID, accountID, fetch)
	must(err)
	record, _, err := sys.Records.FindFirst(ctx, store.Records.Where(store.Records.UserID.Eq(owner.ID)), store.Records.Select(store.Records.ID))
	must(err)
	recordID, _ := golem.Value(record, store.Records.ID).Get()
	_, err = sys.Events.Create(ctx, store.Events.Create(
		store.Events.UserID.Create(owner.ID), store.Events.Kind.Create(store.EventPurchase), store.Events.MoveKind.Create(store.MoveNone),
		store.Events.Date.Create(date), store.Events.Week.Create(date), store.Events.Month.Create(date),
		store.Events.Amount.Create(amount), store.Events.Currency.Create("EUR"), store.Events.Direction.Create(store.DirectionDebit),
		store.Events.AccountID.Create(accountID), store.Events.FaceRecordID.Create(recordID), store.Events.CounterLabel.Create(""),
		store.Events.PayeeKey.Create("shop"), store.Events.CategoryReason.Create(store.CategoryReasonNone),
		store.Events.GroupedBy.Create(store.GroupedByOtherMoneyOut), store.Events.Doubt.Create(store.DoubtNone),
		store.Events.Status.Create(store.RecordBooked), store.Events.Description.Create("CARTE 01/12/26 SHOP"),
		store.Events.Counted.Create(true), store.Events.Spend.Create(amount), store.Events.Received.Create(golem.Decimal{})))
	must(err)
	_, err = sys.Balances.Create(ctx, store.Balances.Create(
		store.Balances.UserID.Create(owner.ID), store.Balances.AccountID.Create(accountID), store.Balances.BalanceType.Create("CLBD"),
		store.Balances.AsOf.Create(date), store.Balances.Amount.Create(amount), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(now)))
	must(err)
	_, err = sys.SyncRuns.Create(ctx, store.SyncRuns.Create(
		store.SyncRuns.UserID.Create(owner.ID), store.SyncRuns.JobID.Create("job-"+owner.Username), store.SyncRuns.Trigger.Create(store.TriggerManual)))
	must(err)
	category, err := sys.Categories.Create(ctx, store.Categories.Create(
		store.Categories.UserID.Create(owner.ID), store.Categories.Name.Create("Pets"), store.Categories.Color.Create(store.ColorAsh)),
		store.Categories.Select(store.Categories.ID))
	must(err)
	categoryID, _ := golem.Value(category, store.Categories.ID).Get()
	_, err = sys.PayeeRules.Create(ctx, store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(owner.ID), store.PayeeRules.PayeeKey.Create("petshop"), store.PayeeRules.CategoryID.Create(categoryID)))
	must(err)
	_, err = sys.RecurringSerieses.Create(ctx, store.RecurringSerieses.Create(
		store.RecurringSerieses.UserID.Create(owner.ID), store.RecurringSerieses.PayeeKey.Create("netflix"), store.RecurringSerieses.Currency.Create("EUR"),
		store.RecurringSerieses.Amount.Create(amount),
		store.RecurringSerieses.Frequency.Create(store.RecurringMonthly), store.RecurringSerieses.Origin.Create(store.RecurringDetected),
		store.RecurringSerieses.LastSeen.Create(date), store.RecurringSerieses.Occurrences.Create(3),
		store.RecurringSerieses.AnchorOn.Create(date), store.RecurringSerieses.AnchorAmount.Create(amount)))
	must(err)
	_, err = sys.PayeeIdentities.Create(ctx, store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(owner.ID), store.PayeeIdentities.PayeeKey.Create("petshop"), store.PayeeIdentities.DisplayName.Create("Pet Shop"),
		store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank), store.PayeeIdentities.Domain.Create("petshop.example"),
		store.PayeeIdentities.DomainSource.Create(store.PayeeDomainUser)))
	must(err)
	_, err = sys.LogoImages.Create(ctx, store.LogoImages.Create(
		store.LogoImages.Domain.Create("petshop-"+owner.Username+".example"), store.LogoImages.Status.Create(store.LogoFound),
		store.LogoImages.Image.Create([]byte("png")), store.LogoImages.ContentType.Create("image/png"), store.LogoImages.ETag.Create("etag"),
		store.LogoImages.FetchedAt.Create(now), store.LogoImages.RetryAfter.Create(now.Add(time.Hour))))
	must(err)
	_, err = sys.LogoSettingses.Create(ctx, store.LogoSettingses.Create(store.LogoSettingses.ID.Create(1), store.LogoSettingses.SealedAPIKey.Create([]byte("sealed"))))
	must(err)
	_, err = sys.DescriptorSettingses.Create(ctx, store.DescriptorSettingses.Create(store.DescriptorSettingses.ID.Create(1), store.DescriptorSettingses.SealedAPIKey.Create([]byte("sealed"))))
	must(err)
	_, err = sys.MailSettingses.Create(ctx, store.MailSettingses.Create(
		store.MailSettingses.ID.Create(1), store.MailSettingses.Host.Create("smtp.example"), store.MailSettingses.Port.Create(587),
		store.MailSettingses.Username.Create("mailer"), store.MailSettingses.SealedPassword.Create([]byte("sealed")),
		store.MailSettingses.FromAddress.Create("nabu@example.test"), store.MailSettingses.Security.Create(store.MailSecurityStartTLS)))
	must(err)
}

func TestSyncAvailabilityOfAnotherUsersConnectionAnswersAsForAMissingOne(t *testing.T) {
	env := newSyncEnv(t)
	alice := newSyncFixture(t, env, "alice", "acc-1")
	bob := newSyncFixture(t, env, "bob", "acc-b")
	day, _ := golem.ParseDate("2026-12-01")
	amount, _ := golem.ParseDecimal("10.00")
	if _, err := env.System.Balances.Create(context.Background(), store.Balances.Create(
		store.Balances.UserID.Create(bob.user.ID), store.Balances.AccountID.Create(bob.accounts[0].id), store.Balances.BalanceType.Create("CLBD"),
		store.Balances.AsOf.Create(day), store.Balances.Amount.Create(amount), store.Balances.Currency.Create("EUR"),
		store.Balances.FetchedAt.Create(env.Clock.Now()))); err != nil {
		t.Fatalf("give bob a fetched balance: %v", err)
	}
	missing := golem.NewUUID([16]byte{0xde, 0xad})

	others := bankAvailabilityOf(t, env, alice.user, bob.session)
	absent := bankAvailabilityOf(t, env, alice.user, missing)

	if others.State != absent.State || others.LastSyncedAt != nil || absent.LastSyncedAt != nil {
		t.Errorf("availability of bob's connection = %+v and of a missing one = %+v, want the same answer with no last sync", others, absent)
	}
}
