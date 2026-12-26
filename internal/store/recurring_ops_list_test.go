package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/events"
	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	invalidationDeadline = 5 * time.Second
	quietPeriod          = 400 * time.Millisecond
)

type liveSeries struct {
	env    *storetest.Env
	ledger *recurringLedger
	stream golem.InvalidationStream
}

func publishEvents(t *testing.T, env *storetest.Env) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- env.App.RunEventPublisher(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("event publisher: %v", err)
		}
	})
	awaitRecordedEventsDelivered(t, env)
}

// awaitRecordedEventsDelivered waits for the fixture's outbox using one
// read-only query per poll without borrowing publisher connections. The
// deadline leaves time for an expired publisher lease to be reclaimed.
func awaitRecordedEventsDelivered(t *testing.T, env *storetest.Env) {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+env.DatabasePath+"?mode=ro")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	limit := 2 * env.App.EventLimits().LeaseDuration
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		states := undeliveredOutboxStates(t, ctx, raw)
		if len(states) == 0 {
			return
		}
		for _, state := range states {
			if state.status == events.DeliveryBlocked || state.status == events.DeliveryRetired {
				t.Fatalf("fixture outbox cannot drain: %+v", states)
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("fixture outbox still has undelivered events after %s: %+v", limit, states)
		case <-ticker.C:
		}
	}
}

type outboxState struct {
	status     events.DeliveryStatus
	failure    events.DeliveryFailureCode
	causations int
}

func undeliveredOutboxStates(t *testing.T, ctx context.Context, raw *sql.DB) []outboxState {
	t.Helper()
	rows, err := raw.QueryContext(ctx, `SELECT COALESCE(d.status, 'pending'), COALESCE(d.last_failure_code, ''), COUNT(DISTINCT o.causation_id)
		FROM _golem_outbox AS o LEFT JOIN _golem_outbox_delivery AS d ON d.causation_id = o.causation_id
		WHERE COALESCE(d.status, 'pending') <> 'delivered' GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		t.Fatalf("read fixture outbox delivery states: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var states []outboxState
	for rows.Next() {
		var state outboxState
		if err := rows.Scan(&state.status, &state.failure, &state.causations); err != nil {
			t.Fatalf("read fixture outbox delivery state: %v", err)
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list fixture outbox delivery states: %v", err)
	}
	return states
}

func openRecurringList(t *testing.T, env *storetest.Env, user storetest.TestUser) golem.InvalidationStream {
	t.Helper()
	stream, err := store.OpenRecurringListInvalidations(context.Background(), env.Caller(t, user, store.ScopeRead))
	if err != nil {
		t.Fatalf("open recurringList invalidations for %s: %v", user.Username, err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

func invalidatedWithin(stream golem.InvalidationStream, window time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), window)
	defer cancel()
	return !errors.Is(stream.Wait(ctx), context.DeadlineExceeded)
}

func (live liveSeries) requireInvalidated(t *testing.T, change string) {
	t.Helper()
	if !invalidatedWithin(live.stream, invalidationDeadline) {
		t.Fatalf("recurringList was not invalidated by %s", change)
	}
}

func newLiveSeries(t *testing.T, opener func(*testing.T, *recurringLedger)) liveSeries {
	t.Helper()
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	opener(t, ledger)
	publishEvents(t, env)
	return liveSeries{env: env, ledger: ledger, stream: openRecurringList(t, env, alice)}
}

func bookedSeries(t *testing.T, ledger *recurringLedger) []golem.UUID {
	t.Helper()
	ids := ledger.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	ledger.reconcile(t)
	return ids
}

func categoryNamed(t *testing.T, ledger *recurringLedger, name string) golem.UUID {
	t.Helper()
	row, err := ledger.env.System.Categories.Create(context.Background(), store.Categories.Create(
		store.Categories.UserID.Create(ledger.owner.ID), store.Categories.Name.Create(name), store.Categories.Color.Create(store.ColorAsh)),
		store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create category %q: %v", name, err)
	}
	id, _ := golem.Value(row, store.Categories.ID).Get()
	return id
}

func payeeNamed(t *testing.T, ledger *recurringLedger, name string) golem.UUID {
	t.Helper()
	row, err := ledger.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(ledger.owner.ID), store.PayeeIdentities.PayeeKey.Create("netflix"),
		store.PayeeIdentities.DisplayName.Create(name), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
		store.PayeeIdentities.Domain.Create("netflix.example"), store.PayeeIdentities.DomainSource.Create(store.PayeeDomainUser)),
		store.PayeeIdentities.Select(store.PayeeIdentities.ID))
	if err != nil {
		t.Fatalf("create payee identity: %v", err)
	}
	id, _ := golem.Value(row, store.PayeeIdentities.ID).Get()
	return id
}

func logoImageFor(t *testing.T, env *storetest.Env, domain string, status store.LogoStatus) {
	t.Helper()
	now := env.Clock.Now()
	_, err := env.System.LogoImages.Create(context.Background(), store.LogoImages.Create(
		store.LogoImages.Domain.Create(domain), store.LogoImages.Status.Create(status),
		store.LogoImages.Image.Create(nil), store.LogoImages.ContentType.Create(""), store.LogoImages.ETag.Create(""),
		store.LogoImages.FetchedAt.Create(now), store.LogoImages.RetryAfter.Create(now)))
	if err != nil {
		t.Fatalf("create logo image: %v", err)
	}
}

func TestRecurringListIsInvalidatedByANewSeries(t *testing.T) {
	live := newLiveSeries(t, func(*testing.T, *recurringLedger) {})

	live.ledger.book(t, monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")...)
	live.ledger.reconcile(t)

	live.requireInvalidated(t, "a new recurring series")
}

func TestRecurringListIsInvalidatedByACategorisedPayment(t *testing.T) {
	var payments []golem.UUID
	var categoryID golem.UUID
	live := newLiveSeries(t, func(t *testing.T, ledger *recurringLedger) {
		payments = bookedSeries(t, ledger)
		categoryID = categoryNamed(t, ledger, "Streaming")
	})

	_, err := live.env.System.Events.Update(context.Background(), store.Events.ByID.Value(payments[len(payments)-1]),
		store.Events.Update(store.Events.CategoryID.Set(categoryID)), store.Events.Select(store.Events.ID))
	if err != nil {
		t.Fatalf("categorise payment: %v", err)
	}

	live.requireInvalidated(t, "a categorised payment")
}

func TestRecurringListIsInvalidatedByARenamedCategory(t *testing.T) {
	var categoryID golem.UUID
	live := newLiveSeries(t, func(t *testing.T, ledger *recurringLedger) {
		payments := bookedSeries(t, ledger)
		categoryID = ledger.categorise(t, payments[len(payments)-1], "Streaming")
	})

	_, err := live.env.System.Categories.Update(context.Background(), store.Categories.ByID.Value(categoryID),
		store.Categories.Update(store.Categories.Name.Set("Shows")), store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("rename category: %v", err)
	}

	live.requireInvalidated(t, "a renamed category")
}

func TestRecurringListIsInvalidatedByAPayeeIdentityRename(t *testing.T) {
	var identityID golem.UUID
	live := newLiveSeries(t, func(t *testing.T, ledger *recurringLedger) {
		bookedSeries(t, ledger)
		identityID = payeeNamed(t, ledger, "Netflix")
	})

	_, err := live.env.System.PayeeIdentities.Update(context.Background(), store.PayeeIdentities.ByID.Value(identityID),
		store.PayeeIdentities.Update(store.PayeeIdentities.DisplayName.Set("Netflix Inc")), store.PayeeIdentities.Select(store.PayeeIdentities.ID))
	if err != nil {
		t.Fatalf("rename payee identity: %v", err)
	}

	live.requireInvalidated(t, "a payee identity rename")
}

func TestRecurringListIsInvalidatedByALogoBecomingFound(t *testing.T) {
	live := newLiveSeries(t, func(t *testing.T, ledger *recurringLedger) {
		bookedSeries(t, ledger)
		payeeNamed(t, ledger, "Netflix")
		logoImageFor(t, ledger.env, "netflix.example", store.LogoNone)
	})

	_, err := live.env.System.LogoImages.Update(context.Background(), store.LogoImages.ByDomain.Value("netflix.example"),
		store.LogoImages.Update(store.LogoImages.Status.Set(store.LogoFound)), store.LogoImages.Select(store.LogoImages.Domain))
	if err != nil {
		t.Fatalf("mark logo found: %v", err)
	}

	live.requireInvalidated(t, "a logo becoming found")
}

func TestRecurringListIgnoresAnotherUsersChanges(t *testing.T) {
	var bob *recurringLedger
	live := newLiveSeries(t, func(t *testing.T, ledger *recurringLedger) {
		bookedSeries(t, ledger)
		bob = newRecurringLedger(t, ledger.env, ledger.env.AddUser(t, "bob", store.RoleMember))
	})

	payments := bookedSeries(t, bob)
	categoryID := bob.categorise(t, payments[len(payments)-1], "Streaming")
	identityID := payeeNamed(t, bob, "Netflix")
	_, err := live.env.System.Categories.Update(context.Background(), store.Categories.ByID.Value(categoryID),
		store.Categories.Update(store.Categories.Name.Set("Shows")), store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("rename bob's category: %v", err)
	}
	_, err = live.env.System.PayeeIdentities.Update(context.Background(), store.PayeeIdentities.ByID.Value(identityID),
		store.PayeeIdentities.Update(store.PayeeIdentities.DisplayName.Set("Netflix Inc")), store.PayeeIdentities.Select(store.PayeeIdentities.ID))
	if err != nil {
		t.Fatalf("rename bob's payee identity: %v", err)
	}

	if invalidatedWithin(live.stream, quietPeriod) {
		t.Fatal("recurringList was invalidated by another user's changes")
	}
}

func TestRecurringListReturnsTheCallersSeriesWithTheirComputedFields(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	bookedSeries(t, newRecurringLedger(t, env, alice))
	bookedSeries(t, newRecurringLedger(t, env, bob))

	response := recurringGraphQL(t, env, alice, `{ recurringList { items { payeeKey name frequency nextExpected } next } }`)

	if !strings.Contains(response, `"payeeKey":"netflix"`) || !strings.Contains(response, `"nextExpected":"2026-12-05"`) || strings.Count(response, `"payeeKey"`) != 1 {
		t.Fatalf("response = %s, want only alice's netflix series with nextExpected 2026-12-05", response)
	}
}

func seriesOfPayee(t *testing.T, env *storetest.Env, owner storetest.TestUser, payeeKey string) golem.UUID {
	t.Helper()
	rows, err := env.System.RecurringSerieses.FindMany(context.Background(),
		store.RecurringSerieses.Where(golem.And(store.RecurringSerieses.UserID.Eq(owner.ID), store.RecurringSerieses.PayeeKey.Eq(payeeKey))),
		store.RecurringSerieses.Select(store.RecurringSerieses.ID))
	if err != nil || len(rows) != 1 {
		t.Fatalf("series of %s for %s: %d rows, %v", payeeKey, owner.Username, len(rows), err)
	}
	id, _ := golem.Value(rows[0], store.RecurringSerieses.ID).Get()
	return id
}

func TestRecurringListReadsOneSeriesOfTheCallerByItsID(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	alicesLedger := newRecurringLedger(t, env, alice)
	alicesLedger.book(t, monthly("spotify", "10.99", "2026-09-07", "2026-10-07", "2026-11-07")...)
	bookedSeries(t, alicesLedger)
	bookedSeries(t, newRecurringLedger(t, env, bob))
	spotify := seriesOfPayee(t, env, alice, "spotify")
	bobsNetflix := seriesOfPayee(t, env, bob, "netflix")
	const byID = `query Series($seriesId: UUID) { recurringList(seriesId: $seriesId) { items { id payeeKey name } next } }`

	one := graphQLResponse(t, env, alice, byID, map[string]any{"seriesId": spotify.String()})
	others := graphQLResponse(t, env, alice, byID, map[string]any{"seriesId": bobsNetflix.String()})

	if !strings.Contains(one, `"payeeKey":"spotify"`) || strings.Count(one, `"payeeKey"`) != 1 {
		t.Fatalf("response = %s, want only alice's spotify series", one)
	}
	if !strings.Contains(others, `"recurringList":{"items":[],"next":null}`) {
		t.Fatalf("response = %s, want no series of another user", others)
	}
}
