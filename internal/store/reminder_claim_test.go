package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/store"
)

const staleClaimWait = time.Hour

func (w reminderWorld) deliveredReminders(t *testing.T) int64 {
	t.Helper()
	count, err := w.env.System.ReminderLogs.Count(context.Background(), store.ReminderLogs.Where(store.ReminderLogs.DeliveredAt.IsNotNull()))
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func (w reminderWorld) awaitDelivered(t *testing.T, want int64) {
	t.Helper()
	deadline := time.Now().Add(mailWaitLimit)
	for w.deliveredReminders(t) != want && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if delivered := w.deliveredReminders(t); delivered != want {
		t.Fatalf("%d reminders marked delivered, want %d", delivered, want)
	}
}

func (w reminderWorld) expectEmails(t *testing.T, want int) {
	t.Helper()
	time.Sleep(mailQuietSpan)
	if delivered := len(w.server.Messages()); delivered != want {
		t.Fatalf("%d emails, want %d", delivered, want)
	}
}

func (w reminderWorld) consentJob(sessionID golem.UUID) queue.Job[store.ReminderPayload] {
	return queue.Job[store.ReminderPayload]{Payload: store.ReminderPayload{UserID: w.ana.ID.String(), Kind: store.ReminderConsentEnding, SubjectKey: sessionID.String()}}
}

func TestAClaimLeftByACrashIsSentOnceItGoesStale(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	if _, err := world.env.System.ReminderLogs.Create(context.Background(), store.ReminderLogs.Create(
		store.ReminderLogs.UserID.Create(world.ana.ID),
		store.ReminderLogs.Kind.Create(store.ReminderConsentEnding),
		store.ReminderLogs.SubjectKey.Create(sessionID.String()),
		store.ReminderLogs.ClaimedAt.Create(world.env.Clock.Now()),
	), store.ReminderLogs.Select(store.ReminderLogs.ID)); err != nil {
		t.Fatalf("leave a crashed claim: %v", err)
	}

	world.scan(t)
	world.env.Clock.Advance(store.ReminderJobTimeout)
	world.scan(t)
	world.expectEmails(t, 0)

	world.env.Clock.Advance(staleClaimWait)
	world.scan(t)
	awaitMessages(t, world.server, 1)
	world.awaitDelivered(t, 1)
	world.scan(t)
	world.expectEmails(t, 1)
}

func TestADeliveredReminderIsNeverResent(t *testing.T) {
	world := newReminderWorld(t)
	world.env.StartWorker(t)
	addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)

	world.scan(t)
	awaitMessages(t, world.server, 1)
	world.awaitDelivered(t, 1)
	world.env.Clock.Advance(staleClaimWait)
	world.scan(t)

	world.expectEmails(t, 1)
}

func TestTwoConcurrentRunsSendAFreshlyClaimedReminderOnce(t *testing.T) {
	connection := newFirstConnection()
	world := newReminderWorld(t, connection.hook())
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := world.consentJob(sessionID)
	secondErr := make(chan error, 1)
	connection.runs(func() {
		secondErr <- store.RunReminder(context.Background(), world.env.System, world.env.Deps, job)
	})

	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("first run: %v", err)
	}
	select {
	case err := <-secondErr:
		if err != nil {
			t.Fatalf("second run: %v", err)
		}
	case <-time.After(mailWaitLimit):
		t.Fatal("the second run never started while the first was sending")
	}

	world.expectEmails(t, 1)
	world.awaitDelivered(t, 1)
}

func TestAReminderNotMarkedDeliveredIsResentOnceAfterItsClaimGoesStale(t *testing.T) {
	world := newReminderWorld(t)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := world.consentJob(sessionID)
	reminderLogWrites(t, world.env, `CREATE TRIGGER "block_reminder_delivery" BEFORE UPDATE OF "delivered_at" ON "reminder_logs" WHEN NEW."delivered_at" IS NOT NULL BEGIN SELECT RAISE(ABORT, 'reminder delivery blocked'); END`)

	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err == nil {
		t.Fatal("the reminder reported success although it was not marked delivered")
	}
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("retry while the claim is fresh: %v", err)
	}
	world.expectEmails(t, 1)

	reminderLogWrites(t, world.env, `DROP TRIGGER "block_reminder_delivery"`)
	world.env.Clock.Advance(staleClaimWait)
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("run after the claim went stale: %v", err)
	}
	world.env.Clock.Advance(staleClaimWait)
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("run after delivery: %v", err)
	}

	world.expectEmails(t, 2)
	world.awaitDelivered(t, 1)
}
