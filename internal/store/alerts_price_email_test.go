package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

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
