package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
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

func raisePriceFor(t *testing.T, world reminderWorld) *recurringLedger {
	t.Helper()
	namedPayee(t, world.env, world.ana, "spotify", "Spotify")
	ledger := newRecurringLedger(t, world.env, world.ana)
	bookRaisedPrice(t, ledger, "spotify", earlierCharges, raisedRecently)
	ledger.reconcile(t)
	return ledger
}

func priceEmails(world reminderWorld) []smtpfake.Message {
	var emails []smtpfake.Message
	for _, message := range world.server.Messages() {
		if strings.HasPrefix(message.Body, "PRICE CHANGE") {
			emails = append(emails, message)
		}
	}
	return emails
}

func awaitPriceEmails(t *testing.T, world reminderWorld, want int) []smtpfake.Message {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if emails := priceEmails(world); len(emails) >= want {
			return emails
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%d price emails, want %d", len(priceEmails(world)), want)
	return nil
}

func expectNoPriceEmail(t *testing.T, world reminderWorld) {
	t.Helper()
	world.env.StartWorker(t)
	time.Sleep(mailQuietSpan)
	if emails := priceEmails(world); len(emails) != 0 {
		t.Fatalf("price emails = %+v, want none", emails)
	}
}

func TestAPriceIncreaseIsEmailedOnceToAUserWhoHasNotOptedOut(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	raisePriceFor(t, world)

	world.scan(t)

	message := awaitPriceEmails(t, world, 1)[0]
	wantBody := "PRICE CHANGE\nSpotify costs more now.\n\n€10.99\n\n" +
		"a month, up from €9.99 since 5 November. That’s €1.00 more a month, €12.00 over a year.\n\n" +
		"Last three payments\n- Spotify · 3 December · new price · −€10.99\n- Spotify · 5 November · new price · −€10.99\n- Spotify · 5 October · −€9.99\n\n" +
		"Next charge 3 January\n\nOpen Recurring: https://nabu.test/recurring\n\n" +
		"You get this because price emails are on. Turn them off: https://nabu.test/settings\n"
	if message.To[0] != "ana@example.test" || message.Subject != "Spotify costs more now." || plainBody(message) != wantBody {
		t.Fatalf("message = %+v\nwant body %q", message, wantBody)
	}
	for _, fragment := range []string{"Spotify costs more now.", "€1.00 more a month", `href="https://nabu.test/recurring"`, `href="https://nabu.test/settings"`, `src="cid:horizon"`} {
		if !strings.Contains(message.HTML, fragment) {
			t.Fatalf("html lacks %q", fragment)
		}
	}
	if len(message.Images) != 1 || message.Images[0].ContentID != "horizon" {
		t.Fatalf("images = %+v, want the header only because the payee has no logo", message.Images)
	}
	world.scan(t)
	time.Sleep(mailQuietSpan)
	if delivered := len(priceEmails(world)); delivered != 1 {
		t.Fatalf("%d price emails after a second scan, want 1", delivered)
	}
}

func TestThePriceEmailListsOnlyThePaymentsOfTheSeriesWhosePriceRose(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	ledger := raisePriceFor(t, world)
	ledger.book(t, monthly("spotify", "39.00", "2026-09-28", "2026-10-28", "2026-11-28")...)
	ledger.reconcile(t)
	if series := recurringSeriesOf(t, world.env.Caller(t, world.ana, store.ScopeRead)); len(series) != 2 {
		t.Fatalf("series = %+v, want the raised one and another of the same payee", series)
	}

	world.scan(t)

	message := awaitPriceEmails(t, world, 1)[0]
	want := "Last three payments\n- Spotify · 3 December · new price · −€10.99\n- Spotify · 5 November · new price · −€10.99\n- Spotify · 5 October · −€9.99\n\n"
	if !strings.Contains(plainBody(message), want) {
		t.Fatalf("body = %q\nwant the rows %q", plainBody(message), want)
	}
}

func TestAPriceIncreaseIsNotEmailedToAUserWhoOptedOut(t *testing.T) {
	world := newReminderWorld(t)
	raisePriceFor(t, world)
	caller := world.env.Caller(t, world.ana, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.UpdateNotificationPreferences, store.UpdateNotificationPreferencesArgs{PriceAlertEmails: false}); err != nil {
		t.Fatalf("opt out: %v", err)
	}

	world.scan(t)

	expectNoPriceEmail(t, world)
}

func TestADismissedAlertIsNotEmailed(t *testing.T) {
	world := newReminderWorld(t)
	raisePriceFor(t, world)
	alert := alertsOf(t, world.env, world.ana)[0]
	if _, err := store.Mutate(context.Background(), world.env.Caller(t, world.ana, store.ScopeReadWrite), store.DismissAlert, store.DismissAlertArgs{AlertID: alert.id}); err != nil {
		t.Fatalf("dismiss: %v", err)
	}

	world.scan(t)

	expectNoPriceEmail(t, world)
}

func bookIncreaseOf(t *testing.T, ledger *recurringLedger, payee string) {
	t.Helper()
	bookRaisedPrice(t, ledger, payee, earlierCharges, raisedRecently)
}

func TestSeveralIncreasesOfOneScanAreOneEmail(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	namedPayee(t, world.env, world.ana, "spotify", "Spotify")
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	ledger := newRecurringLedger(t, world.env, world.ana)
	bookIncreaseOf(t, ledger, "SPOTIFY AB")
	bookIncreaseOf(t, ledger, "NETFLIX")
	ledger.reconcile(t)

	world.scan(t)

	message := awaitPriceEmails(t, world, 1)[0]
	time.Sleep(mailQuietSpan)
	if delivered := len(priceEmails(world)); delivered != 1 {
		t.Fatalf("%d price emails, want one for both increases", delivered)
	}
	want := "PRICE CHANGE\n2 bills cost more now.\n\nTogether that’s €2.00 more a month, €24.00 over a year.\n\n" +
		"What changed\n- Netflix · €9.99 → since 5 November · €10.99\n- Spotify · €9.99 → since 5 November · €10.99\n\n" +
		"Open Recurring: https://nabu.test/recurring\n\n" +
		"You get this because price emails are on. Turn them off: https://nabu.test/settings\n"
	if message.Subject != "2 bills cost more now." || plainBody(message) != want {
		t.Fatalf("message = %+v\nwant body %q", message, want)
	}
}

func TestPayeeNamesInAPriceEmailAreEscapedInTheHTML(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	ledger := newRecurringLedger(t, world.env, world.ana)
	bookIncreaseOf(t, ledger, "AT&T <b>shop</b>")
	ledger.reconcile(t)

	world.scan(t)

	message := awaitPriceEmails(t, world, 1)[0]
	if strings.Contains(message.HTML, "<B>Shop") || !strings.Contains(message.HTML, "At&amp;T &lt;B&gt;Shop&lt;/B&gt; costs more now.") {
		t.Fatalf("payee name is not escaped in the html: %s", message.HTML)
	}
	if !strings.Contains(plainBody(message), "At&T <B>Shop</B> costs more now.") {
		t.Fatalf("the plain text should carry the name as is: %q", message.Body)
	}
}

func plainBody(message smtpfake.Message) string {
	return strings.TrimRight(strings.ReplaceAll(message.Body, "\r\n", "\n"), "\n") + "\n"
}

func storedLogo(t *testing.T, env *storetest.Env, domain, contentType string, image []byte) {
	t.Helper()
	now := env.Clock.Now()
	_, err := env.System.LogoImages.Create(context.Background(), store.LogoImages.Create(
		store.LogoImages.Domain.Create(domain), store.LogoImages.Status.Create(store.LogoFound),
		store.LogoImages.Image.Create(image), store.LogoImages.ContentType.Create(contentType), store.LogoImages.ETag.Create("etag"),
		store.LogoImages.FetchedAt.Create(now), store.LogoImages.RetryAfter.Create(now.Add(time.Hour))))
	if err != nil {
		t.Fatalf("create logo image: %v", err)
	}
}

func priceEmailForNetflix(t *testing.T, world reminderWorld) smtpfake.Message {
	t.Helper()
	world.env.StartWorker(t)
	ledger := newRecurringLedger(t, world.env, world.ana)
	bookIncreaseOf(t, ledger, "NETFLIX")
	ledger.reconcile(t)
	payeeNamed(t, ledger, "Netflix")
	world.scan(t)
	return awaitPriceEmails(t, world, 1)[0]
}

func TestAPriceEmailInlinesTheStoredPayeeLogo(t *testing.T) {
	world := newReminderWorld(t)
	storedLogo(t, world.env, "netflix.example", "image/png", []byte("png-bytes"))

	message := priceEmailForNetflix(t, world)

	if !strings.HasPrefix(message.Subject, "Netflix costs more now.") || len(message.Images) != 2 {
		t.Fatalf("subject %q with %d images", message.Subject, len(message.Images))
	}
	logo := message.Images[1]
	if logo.ContentType != "image/png" || string(logo.Data) != "png-bytes" || !strings.HasPrefix(logo.ContentID, "logo-") || !strings.Contains(message.HTML, `src="cid:`+logo.ContentID+`"`) {
		t.Fatalf("logo = %+v; html does not reference it", logo)
	}
}

func TestAPriceEmailFallsBackToAColourDotWhenThereIsNoUsableLogo(t *testing.T) {
	world := newReminderWorld(t)
	storedLogo(t, world.env, "netflix.example", "image/svg+xml", []byte("<svg/>"))

	message := priceEmailForNetflix(t, world)

	if len(message.Images) != 1 || !strings.Contains(message.HTML, "width:6px;height:6px;border-radius:50%") {
		t.Fatalf("%d images; html lacks the colour dot", len(message.Images))
	}
}

func namedPayee(t *testing.T, env *storetest.Env, owner storetest.TestUser, key, name string) {
	t.Helper()
	_, err := env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(owner.ID), store.PayeeIdentities.PayeeKey.Create(key), store.PayeeIdentities.DisplayName.Create(name),
		store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank), store.PayeeIdentities.Domain.Create(key+".example"),
		store.PayeeIdentities.DomainSource.Create(store.PayeeDomainUser)))
	if err != nil {
		t.Fatalf("name payee %s: %v", key, err)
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
