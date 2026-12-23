package store_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type reminderWorld struct {
	env    *storetest.Env
	server *smtpfake.Server
	ana    storetest.TestUser
}

func newReminderWorld(t *testing.T, options ...smtpfake.Option) reminderWorld {
	t.Helper()
	return reminderWorldOn(t, storetest.New(t), options...)
}

var (
	digestMonday  = time.Date(2026, time.December, 7, 9, 0, 0, 0, time.UTC)
	digestTuesday = digestMonday.Add(24 * time.Hour)
)

func reminderWorldFrom(t *testing.T, start time.Time) reminderWorld {
	t.Helper()
	return reminderWorldOn(t, storetest.New(t, storetest.WithClockStart(start)))
}

type firstConnection struct {
	once   sync.Once
	action chan func()
}

func newFirstConnection() *firstConnection {
	return &firstConnection{action: make(chan func(), 1)}
}

func (c *firstConnection) hook() smtpfake.Option {
	return smtpfake.OnConnect(func() {
		c.once.Do(func() { (<-c.action)() })
	})
}

func (c *firstConnection) runs(action func()) {
	c.action <- action
}

func reminderWorldOn(t *testing.T, env *storetest.Env, options ...smtpfake.Option) reminderWorld {
	t.Helper()
	admin := mailAdmin(t, env)
	server := smtpfake.New(t, options...)
	env.ConfigureMail(t, admin, server)
	ana := env.AddUserWithEmail(t, "ana", store.RoleMember, "ana@example.test")
	return reminderWorld{env: env, server: server, ana: ana}
}

func (w reminderWorld) scan(t *testing.T) {
	t.Helper()
	if err := store.EnqueueDueReminders(context.Background(), w.env.System, w.env.Deps); err != nil {
		t.Fatalf("reminder scan: %v", err)
	}
}

func (w reminderWorld) loggedReminders(t *testing.T) int64 {
	t.Helper()
	count, err := w.env.System.ReminderLogs.Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func (w reminderWorld) addSeries(t *testing.T, owner storetest.TestUser, merchant, lastSeen string, status store.RecurringStatus) golem.UUID {
	t.Helper()
	amount, err := golem.ParseDecimal("12.990")
	if err != nil {
		t.Fatal(err)
	}
	seen, err := golem.ParseDate(lastSeen)
	if err != nil {
		t.Fatal(err)
	}
	row, err := w.env.System.RecurringSerieses.Create(context.Background(), store.RecurringSerieses.Create(
		store.RecurringSerieses.UserID.Create(owner.ID),
		store.RecurringSerieses.PayeeKey.Create(merchant),
		store.RecurringSerieses.Currency.Create("EUR"),
		store.RecurringSerieses.Amount.Create(amount),
		store.RecurringSerieses.Frequency.Create(store.RecurringMonthly),
		store.RecurringSerieses.Status.Create(status),
		store.RecurringSerieses.Origin.Create(store.RecurringDetected),
		store.RecurringSerieses.LastSeen.Create(seen),
		store.RecurringSerieses.Occurrences.Create(4),
		store.RecurringSerieses.AnchorOn.Create(seen),
		store.RecurringSerieses.AnchorAmount.Create(amount),
	), store.RecurringSerieses.Select(store.RecurringSerieses.ID))
	if err != nil {
		t.Fatalf("create series %s: %v", merchant, err)
	}
	id, _ := golem.Value(row, store.RecurringSerieses.ID).Get()
	return id
}

func (w reminderWorld) expectSilence(t *testing.T) {
	t.Helper()
	w.env.StartWorker(t)
	time.Sleep(mailQuietSpan)
	if attempts := w.server.Attempts(); attempts != 0 {
		t.Fatalf("an email was attempted (%d times) although no reminder is due", attempts)
	}
}

func TestEndingBankAccessIsRemindedOnceByEmailAndLogged(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	want := "BANK CONNECTION\nRevolut needs you to reconnect soon.\n\nYour bank’s permission for nabu ends on 6 December. Reconnect before then and syncing carries on without a gap.\n\n" +
		"Takes about a minute\n\nOpen Banks: https://nabu.test/accounts\n\nYou get this because nabu reminds you about recurring payments and bank connections.\n"
	if message.To[0] != "ana@example.test" || message.Subject != "Revolut needs you to reconnect soon." || plainBody(message) != want {
		t.Fatalf("message = %+v\nwant body %q", message, want)
	}
	if !strings.Contains(message.HTML, "Revolut needs you to reconnect soon.") || !strings.Contains(message.HTML, `href="https://nabu.test/accounts"`) {
		t.Fatalf("html lacks the headline or the link: %s", message.HTML)
	}
	world.scan(t)
	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails after a second scan, want 1", delivered)
	}
	logs, err := world.env.System.ReminderLogs.FindMany(context.Background(), store.ReminderLogs.Where(golem.All[store.ReminderLog]()), store.ReminderLogs.Select(store.ReminderLogs.Kind, store.ReminderLogs.SubjectKey))
	if err != nil || len(logs) != 1 {
		t.Fatalf("reminder logs = %d, error %v; want 1", len(logs), err)
	}
	if kind, _ := golem.Value(logs[0], store.ReminderLogs.Kind).Get(); kind != store.ReminderConsentEnding {
		t.Fatalf("logged kind = %q", kind)
	}
	if subject, _ := golem.Value(logs[0], store.ReminderLogs.SubjectKey).Get(); subject != sessionID.String() {
		t.Fatalf("logged subject = %q, want the session id", subject)
	}
}

func TestScanningTwiceBeforeDeliveryQueuesOneReminder(t *testing.T) {
	world := newReminderWorld(t)
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)

	world.scan(t)
	world.scan(t)
	world.env.StartWorker(t)

	awaitMessages(t, world.server, 1)
	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails, want 1", delivered)
	}
}

func TestBankAccessOutsideTheWindowOrNotActiveIsNotReminded(t *testing.T) {
	world := newReminderWorld(t)
	now := world.env.Clock.Now()
	addSession(t, world.env, world.ana, "FarAway", now.Add(world.env.Deps.Policy.ConsentWarnWindow+24*time.Hour), store.SessionActive)
	addSession(t, world.env, world.ana, "AlreadyOver", now.Add(-time.Hour), store.SessionActive)
	addSession(t, world.env, world.ana, "Revoked", now.Add(24*time.Hour), store.SessionRevoked)

	world.scan(t)

	world.expectSilence(t)
}

func TestBankAccessEndingExactlyAtTheReminderWindowIsNotRemindedYet(t *testing.T) {
	world := newReminderWorld(t)
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(world.env.Deps.Policy.ConsentWarnWindow), store.SessionActive)

	world.scan(t)

	world.expectSilence(t)
}

func TestBankAccessInsideTheConfiguredWarnWindowIsReminded(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(world.env.Deps.Policy.ConsentWarnWindow-time.Hour), store.SessionActive)

	world.scan(t)

	if message := awaitMessages(t, world.server, 1)[0]; message.Subject != "Revolut needs you to reconnect soon." {
		t.Fatalf("subject = %q, want the ending-access reminder", message.Subject)
	}
}

func TestBankAccessOfAReplacedConnectionIsNotReminded(t *testing.T) {
	world := newReminderWorld(t)
	now := world.env.Clock.Now()
	bankConnection(t, world.env, world.ana, "Revolut", store.SessionActive, now.Add(36*time.Hour))
	bankConnection(t, world.env, world.ana, "Revolut", store.SessionActive, now.Add(90*24*time.Hour))

	world.scan(t)

	world.expectSilence(t)
}

func TestAMondayScanSendsOneDigestOfTheChargesDueThatWeek(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	for key, name := range map[string]string{"anki": "Anki", "bolt": "Bolt", "cloud": "Cloud", "drive": "Drive", "edge": "Edge"} {
		namedPayee(t, world.env, world.ana, key, name)
	}
	world.addSeries(t, world.ana, "anki", "2026-11-07", store.RecurringActive)
	world.addSeries(t, world.ana, "bolt", "2026-11-08", store.RecurringActive)
	world.addSeries(t, world.ana, "cloud", "2026-11-09", store.RecurringActive)
	world.addSeries(t, world.ana, "drive", "2026-11-13", store.RecurringActive)
	world.addSeries(t, world.ana, "edge", "2026-11-14", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	want := "COMING UP\n4 charges this week.\n\nThis week\n" +
		"- Anki · Today · −€12.99\n- Bolt · Tomorrow · −€12.99\n- Cloud · Wednesday · −€12.99\n- Drive · Sunday · −€12.99\n\nTotal €51.96\n\n" +
		"Open Recurring: https://nabu.test/recurring\n\nYou get this because nabu reminds you about recurring payments and bank connections.\n"
	if message.Subject != "4 charges this week." || plainBody(message) != want {
		t.Fatalf("message = %+v\nwant body %q", message, want)
	}
	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails, want one digest for the week", delivered)
	}
}

func TestAWeekWithOneChargeNamesItInTheHeadline(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	world.addSeries(t, world.ana, "gym", "2026-11-20", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	want := "COMING UP\nNetflix charges you this week.\n\nThis week\n- Netflix · Tomorrow · −€12.99\n\n" +
		"Open Recurring: https://nabu.test/recurring\n\nYou get this because nabu reminds you about recurring payments and bank connections.\n"
	if message.Subject != "Netflix charges you this week." || plainBody(message) != want {
		t.Fatalf("message = %+v\nwant body %q", message, want)
	}
	for _, fragment := range []string{"Netflix charges you this week.", "Tomorrow", "€", `href="https://nabu.test/recurring"`} {
		if !strings.Contains(message.HTML, fragment) {
			t.Fatalf("html lacks %q", fragment)
		}
	}
}

func TestATuesdayScanSendsTheDigestWhenNoMondayScanDeliveredOne(t *testing.T) {
	world := reminderWorldFrom(t, digestTuesday)
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	world.addSeries(t, world.ana, "netflix", "2026-11-10", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	if message.Subject != "Netflix charges you this week." {
		t.Fatalf("subject = %q", message.Subject)
	}
	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails, want one digest", delivered)
	}
}

func TestATuesdayScanSendsNothingForAChargeDueOnNextMonday(t *testing.T) {
	world := reminderWorldFrom(t, digestTuesday)
	world.addSeries(t, world.ana, "netflix", "2026-11-14", store.RecurringActive)

	world.scan(t)

	world.expectSilence(t)
}

func TestATuesdayScanDigestListsTheThursdayChargeButNotOneDueNextMonday(t *testing.T) {
	world := reminderWorldFrom(t, digestTuesday)
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	namedPayee(t, world.env, world.ana, "gym", "Gym")
	world.addSeries(t, world.ana, "netflix", "2026-11-10", store.RecurringActive)
	world.addSeries(t, world.ana, "gym", "2026-11-14", store.RecurringActive)
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	body := plainBody(message)
	if !strings.Contains(body, "- Netflix · Thursday") {
		t.Fatalf("digest does not list the Thursday charge: %q", body)
	}
	if strings.Contains(body, "Gym") {
		t.Fatalf("digest lists the charge due next Monday: %q", body)
	}
}

func TestAMondayScanSendsTheDigestWhenSundaysDigestWasClaimedBeforeMidnightButDeliveredAfter(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	sundayClaim := time.Date(2026, time.December, 6, 23, 59, 0, 0, time.UTC)
	if _, err := world.env.System.ReminderLogs.Create(context.Background(), store.ReminderLogs.Create(
		store.ReminderLogs.UserID.Create(world.ana.ID),
		store.ReminderLogs.Kind.Create(store.ReminderChargeUpcoming),
		store.ReminderLogs.SubjectKey.Create("gym@EUR@2026-12-06"),
		store.ReminderLogs.ClaimedAt.Create(sundayClaim),
		store.ReminderLogs.DeliveredAt.Create(sundayClaim.Add(2*time.Minute)),
	), store.ReminderLogs.Select(store.ReminderLogs.ID)); err != nil {
		t.Fatalf("log the Sunday digest: %v", err)
	}
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	if message.Subject != "Netflix charges you this week." {
		t.Fatalf("subject = %q", message.Subject)
	}
}

func TestAMondayScanSendsTheDigestWhenLastWeeksDigestWasRetriedAndDeliveredAfterMidnight(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	mondayRetry := time.Date(2026, time.December, 7, 0, 5, 0, 0, time.UTC)
	if _, err := world.env.System.ReminderLogs.Create(context.Background(), store.ReminderLogs.Create(
		store.ReminderLogs.UserID.Create(world.ana.ID),
		store.ReminderLogs.Kind.Create(store.ReminderChargeUpcoming),
		store.ReminderLogs.SubjectKey.Create("gym@EUR@2026-12-06"),
		store.ReminderLogs.ClaimedAt.Create(mondayRetry),
		store.ReminderLogs.DeliveredAt.Create(mondayRetry.Add(time.Minute)),
	), store.ReminderLogs.Select(store.ReminderLogs.ID)); err != nil {
		t.Fatalf("log the retried Sunday digest: %v", err)
	}
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	if message.Subject != "Netflix charges you this week." {
		t.Fatalf("subject = %q", message.Subject)
	}
}

func TestATuesdayScanSendsNoDigestWhenMondayAlreadyDeliveredOne(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	world.env.StartWorker(t)
	world.scan(t)
	awaitMessages(t, world.server, 1)
	world.awaitDelivered(t, 1)
	world.addSeries(t, world.ana, "spotify", "2026-11-10", store.RecurringActive)

	world.env.Clock.Advance(24 * time.Hour)
	world.scan(t)

	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails after the Tuesday scan, want only Monday's", delivered)
	}
}

func TestASecondScanOnTheSameMondayDoesNotResendTheDigest(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	world.addSeries(t, world.ana, "spotify", "2026-11-10", store.RecurringActive)
	world.env.StartWorker(t)
	world.scan(t)
	awaitMessages(t, world.server, 1)
	world.awaitDelivered(t, 2)

	world.env.Clock.Advance(6 * time.Hour)
	world.scan(t)

	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails after a second Monday scan, want 1", delivered)
	}
}

func TestAChargeOfASeriesWhosePriceVariesIsShownAsApproximate(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	namedPayee(t, world.env, world.ana, "power", "Power")
	namedPayee(t, world.env, world.ana, "netflix", "Netflix")
	varying := world.addSeries(t, world.ana, "power", "2026-11-09", store.RecurringActive)
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	if _, err := world.env.System.RecurringSerieses.UpdateMany(context.Background(),
		store.RecurringSerieses.ID.Eq(varying),
		store.RecurringSerieses.UpdateMany(store.RecurringSerieses.Pricing.Set(store.RecurringVarying)),
	); err != nil {
		t.Fatal(err)
	}
	world.env.StartWorker(t)

	world.scan(t)

	message := awaitMessages(t, world.server, 1)[0]
	body := plainBody(message)
	for _, line := range []string{"- Power · Wednesday · about −€12.99\n", "- Netflix · Tomorrow · −€12.99\n", "Total about €25.98\n"} {
		if !strings.Contains(body, line) {
			t.Fatalf("body lacks %q:\n%s", line, body)
		}
	}
	if !strings.Contains(message.HTML, `about <span class="ink3" style="color:#8a857c">−€</span>12`) {
		t.Fatalf("html does not mark the varying amount as approximate: %s", message.HTML)
	}
}

func TestReplacedSeriesDueTheSameDayIsRemindedOnce(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	original := world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	world.env.StartWorker(t)
	world.scan(t)
	awaitMessages(t, world.server, 1)

	if _, err := world.env.System.RecurringSerieses.Delete(context.Background(), store.RecurringSerieses.ByID.Value(original)); err != nil {
		t.Fatal(err)
	}
	replacement := world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	if replacement == original {
		t.Fatal("replacement series kept the original id")
	}
	world.scan(t)

	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails after the series was replaced, want 1", delivered)
	}
}

func TestDismissedSeriesIsNeverReminded(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringDismissed)

	world.scan(t)

	world.expectSilence(t)
}

func TestSeriesDismissedAfterQueuingIsSkippedWithoutALog(t *testing.T) {
	world := reminderWorldFrom(t, digestMonday)
	seriesID := world.addSeries(t, world.ana, "netflix", "2026-11-08", store.RecurringActive)
	world.scan(t)

	if _, err := world.env.System.RecurringSerieses.UpdateMany(context.Background(),
		store.RecurringSerieses.ID.Eq(seriesID),
		store.RecurringSerieses.UpdateMany(store.RecurringSerieses.Status.Set(store.RecurringDismissed)),
	); err != nil {
		t.Fatal(err)
	}

	world.expectSilence(t)
	if logged := world.loggedReminders(t); logged != 0 {
		t.Fatalf("%d reminders logged for a dismissed series", logged)
	}
}

func TestUserWithoutAnEmailIsNotReminded(t *testing.T) {
	world := newReminderWorld(t)
	bob := world.env.AddUser(t, "bob", store.RoleMember)
	addSession(t, world.env, bob, "Revolut", world.env.Clock.Now().Add(24*time.Hour), store.SessionActive)

	world.scan(t)

	world.expectSilence(t)
}

func TestScanQueuesNothingWhileMailIsNotConfigured(t *testing.T) {
	env := storetest.New(t)
	admin := mailAdmin(t, env)
	ana := env.AddUserWithEmail(t, "ana", store.RoleMember, "ana@example.test")
	addSession(t, env, ana, "Revolut", env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	if err := store.EnqueueDueReminders(context.Background(), env.System, env.Deps); err != nil {
		t.Fatalf("scan without mail settings: %v", err)
	}
	server := smtpfake.New(t)
	env.ConfigureMail(t, admin, server)

	env.StartWorker(t)
	time.Sleep(mailQuietSpan)

	if attempts := server.Attempts(); attempts != 0 {
		t.Fatalf("a reminder queued while mail was unconfigured was sent (%d attempts)", attempts)
	}
}

func TestEachUserIsRemindedOnlyAboutTheirOwnBank(t *testing.T) {
	world := newReminderWorld(t)
	ben := world.env.AddUserWithEmail(t, "ben", store.RoleMember, "ben@example.test")
	addSession(t, world.env, world.ana, "AnaBank", world.env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	addSession(t, world.env, ben, "BenBank", world.env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	world.env.StartWorker(t)

	world.scan(t)

	for _, message := range awaitMessages(t, world.server, 2) {
		own := map[string]string{"ana@example.test": "AnaBank", "ben@example.test": "BenBank"}[message.To[0]]
		other := map[string]string{"ana@example.test": "BenBank", "ben@example.test": "AnaBank"}[message.To[0]]
		if !strings.Contains(message.Subject, own) || strings.Contains(message.Subject+message.Body, other) {
			t.Fatalf("message to %s = %+v", message.To[0], message)
		}
	}
}

func TestFailedDeliveryLeavesNoLogSoTheNextScanRetries(t *testing.T) {
	world := newReminderWorld(t, smtpfake.RejectRecipients(451, "try again later"))
	admin := world.env.AddUser(t, "second-admin", store.RoleAdmin)
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	world.env.StartWorker(t)
	world.scan(t)
	awaitAttempts(t, world.server, 3)
	time.Sleep(mailQuietSpan)
	if logged := world.loggedReminders(t); logged != 0 {
		t.Fatalf("%d reminders logged although nothing was delivered", logged)
	}

	healthy := smtpfake.New(t)
	world.env.ConfigureMail(t, admin, healthy)
	world.scan(t)

	awaitMessages(t, healthy, 1)
	deadline := time.Now().Add(mailWaitLimit)
	for world.loggedReminders(t) != 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if logged := world.loggedReminders(t); logged != 1 {
		t.Fatalf("%d reminders logged after the delivery, want 1", logged)
	}
}

func TestPermanentDeliveryFailureIsNotRetriedAndNotLogged(t *testing.T) {
	world := newReminderWorld(t, smtpfake.RejectRecipients(550, "no such mailbox"))
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(24*time.Hour), store.SessionActive)
	world.env.StartWorker(t)

	world.scan(t)

	awaitAttempts(t, world.server, 1)
	time.Sleep(mailQuietSpan)
	if attempts := world.server.Attempts(); attempts != 1 {
		t.Fatalf("permanent failure was attempted %d times, want 1", attempts)
	}
	if logged := world.loggedReminders(t); logged != 0 {
		t.Fatalf("%d reminders logged for an undeliverable address", logged)
	}
}
