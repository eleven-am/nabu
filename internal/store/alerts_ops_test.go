package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type alertView struct {
	id        golem.UUID
	from      string
	to        string
	changedOn string
	read      bool
	dismissed bool
}

func alertsOf(t *testing.T, env *storetest.Env, owner storetest.TestUser) []alertView {
	t.Helper()
	rows, err := env.Caller(t, owner, store.ScopeRead).Alerts.FindMany(context.Background(),
		store.Alerts.Where(golem.All[store.Alert]()),
		store.Alerts.OrderBy(store.Alerts.ChangedOn.Asc(), store.Alerts.ID.Asc()),
		store.Alerts.Select(store.Alerts.ID, store.Alerts.FromAmount, store.Alerts.ToAmount, store.Alerts.ChangedOn, store.Alerts.ReadAt, store.Alerts.DismissedAt))
	if err != nil {
		t.Fatalf("read alerts: %v", err)
	}
	views := make([]alertView, 0, len(rows))
	for _, row := range rows {
		id, _ := golem.Value(row, store.Alerts.ID).Get()
		from, _ := golem.Value(row, store.Alerts.FromAmount).Get()
		to, _ := golem.Value(row, store.Alerts.ToAmount).Get()
		changedOn, _ := golem.Value(row, store.Alerts.ChangedOn).Get()
		_, read := golem.Value(row, store.Alerts.ReadAt).Get()
		_, dismissed := golem.Value(row, store.Alerts.DismissedAt).Get()
		views = append(views, alertView{id: id, from: from.String(), to: to.String(), changedOn: changedOn.String(), read: read, dismissed: dismissed})
	}
	return views
}

func bookRaisedPrice(t *testing.T, ledger *recurringLedger, payee string, before []string, after []string) {
	t.Helper()
	ledger.book(t, monthly(payee, "9.99", before...)...)
	ledger.book(t, monthly(payee, "10.99", after...)...)
}

var (
	earlierCharges = []string{"2026-08-05", "2026-09-05", "2026-10-05"}
	raisedRecently = []string{"2026-11-05", "2026-12-03"}
)

func TestAnIncreaseOfTheLastThirtyDaysRaisesOneAlertThatReconcilingAgainKeeps(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)

	ledger.reconcile(t)
	ledger.reconcile(t)

	alerts := alertsOf(t, env, alice)
	if len(alerts) != 1 || alerts[0].from != "9.99" || alerts[0].to != "10.99" || alerts[0].changedOn != "2026-11-05" || alerts[0].read || alerts[0].dismissed {
		t.Fatalf("alerts = %+v, want one unread alert from 9.99 to 10.99 since 2026-11-05", alerts)
	}
}

func TestADecreaseRaisesNoAlert(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("spotify", "10.99", "2026-08-01", "2026-09-01", "2026-10-01")...)
	ledger.book(t, monthly("spotify", "9.99", "2026-11-01", "2026-12-01")...)

	ledger.reconcile(t)

	if alerts := alertsOf(t, env, alice); len(alerts) != 0 {
		t.Fatalf("alerts = %+v, want none for a decrease", alerts)
	}
}

func TestAnIncreaseOlderThanThirtyDaysRaisesNoAlert(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", []string{"2026-06-01", "2026-07-01", "2026-08-01"}, []string{"2026-09-01", "2026-10-01", "2026-11-01"})

	ledger.reconcile(t)

	if alerts := alertsOf(t, env, alice); len(alerts) != 0 {
		t.Fatalf("alerts = %+v, want none so that importing history does not flood", alerts)
	}
}

func TestReconcilingKeepsAnAlertReadAndDismissed(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	ctx := context.Background()
	alert := alertsOf(t, env, alice)[0]
	if _, err := store.Mutate(ctx, caller, store.MarkAlertsRead, store.MarkAlertsReadArgs{}); err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if _, err := store.Mutate(ctx, caller, store.DismissAlert, store.DismissAlertArgs{AlertID: alert.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	ledger.reconcile(t)

	alerts := alertsOf(t, env, alice)
	if len(alerts) != 1 || alerts[0].id != alert.id || !alerts[0].read || !alerts[0].dismissed {
		t.Fatalf("alerts = %+v, want the same alert still read and dismissed", alerts)
	}
}

func TestAnotherPriceChangeOfTheSameSeriesRaisesANewAlert(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	first := alertsOf(t, env, alice)[0]
	if _, err := store.Mutate(context.Background(), caller, store.DismissAlert, store.DismissAlertArgs{AlertID: first.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	env.Clock.Advance(24 * time.Hour)
	ledger.book(t, monthly("spotify", "11.99", "2027-01-03", "2027-01-31")...)
	env.Clock.Advance(58 * 24 * time.Hour)

	ledger.reconcile(t)

	alerts := alertsOf(t, env, alice)
	if len(alerts) != 2 || !alerts[0].dismissed || alerts[1].dismissed || alerts[1].to != "11.99" || alerts[1].changedOn != "2027-01-03" {
		t.Fatalf("alerts = %+v, want the old one dismissed and a new unread one at 11.99", alerts)
	}
}

func TestMarkAlertsReadMarksOnlyTheCallersAlerts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	for _, owner := range []storetest.TestUser{alice, bob} {
		ledger := newRecurringLedger(t, env, owner)
		bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
		ledger.reconcile(t)
	}

	if _, err := store.Mutate(context.Background(), env.Caller(t, alice, store.ScopeReadWrite), store.MarkAlertsRead, store.MarkAlertsReadArgs{}); err != nil {
		t.Fatalf("mark read: %v", err)
	}

	if got := alertsOf(t, env, alice); len(got) != 1 || !got[0].read {
		t.Fatalf("alice alerts = %+v, want read", got)
	}
	if got := alertsOf(t, env, bob); len(got) != 1 || got[0].read {
		t.Fatalf("bob alerts = %+v, want untouched", got)
	}
}

func TestAnotherUserCannotDismissAnAlert(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	alert := alertsOf(t, env, alice)[0]

	_, err := store.Mutate(context.Background(), env.Caller(t, bob, store.ScopeReadWrite), store.DismissAlert, store.DismissAlertArgs{AlertID: alert.id})

	if err == nil {
		t.Fatal("bob dismissed alice's alert")
	}
	if got := alertsOf(t, env, alice); got[0].dismissed {
		t.Fatalf("alerts = %+v, want alice's alert untouched", got)
	}
	if got := alertsOf(t, env, bob); len(got) != 0 {
		t.Fatalf("bob can read %+v", got)
	}
}

func TestAlertMutationsNeedAReadWriteCredential(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	read := env.Caller(t, alice, store.ScopeRead)

	if _, err := store.Mutate(context.Background(), read, store.MarkAlertsRead, store.MarkAlertsReadArgs{}); err == nil {
		t.Fatal("a read-only credential marked alerts read")
	}
	if _, err := store.Mutate(context.Background(), read, store.DismissAlert, store.DismissAlertArgs{AlertID: alertsOf(t, env, alice)[0].id}); err == nil {
		t.Fatal("a read-only credential dismissed an alert")
	}
}

func TestNotificationPreferencesDefaultToPriceAlertEmailsOnAndCanBeSwitchedOff(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	ctx := context.Background()

	initial, err := store.ViewNotificationPreferences(ctx, caller, store.NotificationPreferencesArgs{})
	if err != nil || !initial.PriceAlertEmails {
		t.Fatalf("initial = %+v, %v; want emails on", initial, err)
	}
	if _, err := store.Mutate(ctx, caller, store.UpdateNotificationPreferences, store.UpdateNotificationPreferencesArgs{PriceAlertEmails: false}); err != nil {
		t.Fatalf("update: %v", err)
	}
	off, err := store.ViewNotificationPreferences(ctx, caller, store.NotificationPreferencesArgs{})
	if err != nil || off.PriceAlertEmails {
		t.Fatalf("after switching off = %+v, %v", off, err)
	}
	if _, err := store.Mutate(ctx, caller, store.UpdateNotificationPreferences, store.UpdateNotificationPreferencesArgs{PriceAlertEmails: true}); err != nil {
		t.Fatalf("update again: %v", err)
	}
	if on, err := store.ViewNotificationPreferences(ctx, caller, store.NotificationPreferencesArgs{}); err != nil || !on.PriceAlertEmails {
		t.Fatalf("after switching on = %+v, %v", on, err)
	}
}

func TestUnreadAlertCountMatchesEveryListedAlertAndCountsOnlyOwnUnreadUndismissed(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	ctx := context.Background()
	changedOn, _ := golem.ParseDate("2026-12-01")
	raise := func(owner storetest.TestUser, email string) {
		if _, err := env.System.Alerts.Create(ctx, store.Alerts.Create(
			store.Alerts.UserID.Create(owner.ID), store.Alerts.Kind.Create(store.AlertInviteLocked), store.Alerts.SeriesID.CreateNull(),
			store.Alerts.FromAmount.CreateNull(), store.Alerts.ToAmount.CreateNull(), store.Alerts.Currency.CreateNull(),
			store.Alerts.InviteEmail.Create(email), store.Alerts.ChangedOn.Create(changedOn))); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 55 {
		raise(alice, fmt.Sprintf("guest%d@example.test", i))
	}
	raise(bob, "bob-guest@example.test")
	caller := env.Caller(t, alice, store.ScopeReadWrite)
	if _, err := store.Mutate(ctx, caller, store.DismissAlert, store.DismissAlertArgs{AlertID: alertsOf(t, env, alice)[0].id}); err != nil {
		t.Fatal(err)
	}

	count, err := store.AlertUnreadCount(ctx, caller, store.AlertListArgs{})
	listed, listErr := store.EveryPage(ctx, caller, store.ListAlerts, store.AlertListArgs{})

	if err != nil || listErr != nil || count != 54 || len(listed) != 54 {
		t.Fatalf("unread count = %d (%v), listed %d (%v); want all 54 unread listed and counted", count, err, len(listed), listErr)
	}
	if _, err = store.Mutate(ctx, caller, store.MarkAlertsRead, store.MarkAlertsReadArgs{}); err != nil {
		t.Fatal(err)
	}
	if count, err = store.AlertUnreadCount(ctx, caller, store.AlertListArgs{}); err != nil || count != 0 {
		t.Fatalf("unread count after marking read = %d, %v", count, err)
	}
}

func TestEachAlertKindFillsExactlyItsOwnColumns(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	ledger := newRecurringLedger(t, env, admin)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	identityInvite(t, env, admin)
	for range 5 {
		identityRefusedWith(t, signUpAs(t, env, "guest", identityInviteeEmail, "AAAAAA"), "INVITE_INVALID")
	}

	rows, err := env.System.Alerts.FindMany(context.Background(), store.Alerts.Where(golem.All[store.Alert]()),
		store.Alerts.Select(store.Alerts.Kind, store.Alerts.SeriesID, store.Alerts.FromAmount, store.Alerts.ToAmount, store.Alerts.Currency, store.Alerts.InviteEmail))
	if err != nil || len(rows) != 2 {
		t.Fatalf("alerts = %d, %v; want one of each kind", len(rows), err)
	}
	for _, row := range rows {
		kind, _ := golem.Value(row, store.Alerts.Kind).Get()
		series := golem.Value(row, store.Alerts.SeriesID).IsPresent()
		amounts := golem.Value(row, store.Alerts.FromAmount).IsPresent() && golem.Value(row, store.Alerts.ToAmount).IsPresent() && golem.Value(row, store.Alerts.Currency).IsPresent()
		noAmounts := !golem.Value(row, store.Alerts.FromAmount).IsPresent() && !golem.Value(row, store.Alerts.ToAmount).IsPresent() && !golem.Value(row, store.Alerts.Currency).IsPresent()
		invite := golem.Value(row, store.Alerts.InviteEmail).IsPresent()
		switch kind {
		case store.AlertPriceIncrease:
			if !series || !amounts || invite {
				t.Errorf("price increase: series %v, amounts %v, invite email %v", series, amounts, invite)
			}
		case store.AlertInviteLocked:
			if series || !noAmounts || !invite {
				t.Errorf("invite locked: series %v, no amounts %v, invite email %v", series, noAmounts, invite)
			}
		default:
			t.Errorf("unexpected kind %q", kind)
		}
	}
}

func TestARiseOverTenPercentConfirmedTwiceRaisesOneAlertOnTheSameSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("netflix", "13.49", "2026-05-05", "2026-06-05", "2026-07-05", "2026-08-05", "2026-09-05", "2026-10-05")...)
	ledger.book(t, monthly("netflix", "15.49", "2026-11-05", "2026-12-03")...)

	ledger.reconcile(t)

	series := recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead))
	if len(series) != 1 || series[0].occurrences != 8 || series[0].amount != "15.49" {
		t.Fatalf("series = %+v, want one series of 8 payments at 15.49", series)
	}
	alerts := alertsOf(t, env, alice)
	if len(alerts) != 1 || alerts[0].from != "13.49" || alerts[0].to != "15.49" || alerts[0].changedOn != "2026-11-05" {
		t.Fatalf("alerts = %+v, want one alert from 13.49 to 15.49 since 2026-11-05", alerts)
	}
}

func TestAlertsOfARemovedSeriesLeaveTheLiveAlertsQuery(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	if alerts := alertsOf(t, env, alice); len(alerts) != 1 {
		t.Fatalf("alerts = %+v, want one before the series ends", alerts)
	}
	publishEvents(t, env)
	stream, err := store.OpenAlertsInvalidations(context.Background(), env.Caller(t, alice, store.ScopeRead))
	if err != nil {
		t.Fatalf("open alerts invalidations: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	if _, err := env.System.RecurringSerieses.UpdateMany(context.Background(), golem.All[store.RecurringSeries](), store.RecurringSerieses.UpdateMany(store.RecurringSerieses.Occurrences.Set(9))); err != nil {
		t.Fatalf("change the series: %v", err)
	}
	if invalidatedWithin(stream, quietPeriod) {
		t.Fatal("alerts was invalidated by a series change that left its alerts alone")
	}

	env.Clock.Advance(90 * 24 * time.Hour)
	ledger.reconcile(t)

	if alerts := alertsOf(t, env, alice); len(alerts) != 0 {
		t.Fatalf("alerts = %+v, want none once the series is removed", alerts)
	}
	if !invalidatedWithin(stream, invalidationDeadline) {
		t.Fatal("alerts was not invalidated when its series was removed")
	}
}
