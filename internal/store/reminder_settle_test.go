package store_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const concurrentReminderRuns = 6

func wallClockReminderWorld(t *testing.T, options ...smtpfake.Option) reminderWorld {
	t.Helper()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatalf("load zone: %v", err)
	}
	start := time.Date(2026, time.December, 4, 13, 0, 0, 123456789, paris)
	return reminderWorldOn(t, storetest.New(t, storetest.WithClockStart(start)), options...)
}

func TestAFailedSendOnAWallClockReleasesItsClaimSoTheRetryResends(t *testing.T) {
	world := wallClockReminderWorld(t, smtpfake.RejectRecipients(451, "try again later"))
	admin := world.env.AddUser(t, "second-admin", store.RoleAdmin)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := world.consentJob(sessionID)

	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err == nil {
		t.Fatal("the failed send reported success")
	}
	if logged := world.loggedReminders(t); logged != 0 {
		t.Fatalf("%d reminders still claimed after the failed send, want the claim released", logged)
	}

	healthy := smtpfake.New(t)
	world.env.ConfigureMail(t, admin, healthy)
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("retry: %v", err)
	}
	awaitMessages(t, healthy, 1)
	world.awaitDelivered(t, 1)
}

func TestAReminderOnlyMarksItsOwnClaimDelivered(t *testing.T) {
	connection := newFirstConnection()
	world := wallClockReminderWorld(t, connection.hook())
	connection.runs(func() { world.replaceClaimsWithAnotherRuns(t) })
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)

	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, world.consentJob(sessionID)); err == nil {
		t.Fatal("the reminder reported success although its own claim row was gone")
	}
	if delivered := world.deliveredReminders(t); delivered != 0 {
		t.Fatalf("%d claims marked delivered, want another run's claim left alone", delivered)
	}
}

func TestRemindersClaimedAtTheSameMomentAreSentOnceAndNeitherRunFails(t *testing.T) {
	world := wallClockReminderWorld(t)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := world.consentJob(sessionID)

	start := make(chan struct{})
	failures := make(chan error, concurrentReminderRuns)
	var runs sync.WaitGroup
	for range concurrentReminderRuns {
		runs.Go(func() {
			<-start
			failures <- store.RunReminder(context.Background(), world.env.System, world.env.Deps, job)
		})
	}
	close(start)
	runs.Wait()
	close(failures)

	for err := range failures {
		if err != nil {
			t.Fatalf("a concurrent run failed instead of skipping the claimed reminder: %v", err)
		}
	}
	world.expectEmails(t, 1)
	world.awaitDelivered(t, 1)
}

func (w reminderWorld) replaceClaimsWithAnotherRuns(t *testing.T) {
	ctx := context.Background()
	claims, err := w.env.System.ReminderLogs.FindMany(ctx, store.ReminderLogs.Select(store.ReminderLogs.Kind, store.ReminderLogs.SubjectKey))
	if err != nil {
		t.Errorf("read claims: %v", err)
		return
	}
	if _, err := w.env.System.ReminderLogs.DeleteMany(ctx, store.ReminderLogs.DeliveredAt.IsNull()); err != nil {
		t.Errorf("drop claims: %v", err)
		return
	}
	for _, claim := range claims {
		kind, _ := golem.Value(claim, store.ReminderLogs.Kind).Get()
		subject, _ := golem.Value(claim, store.ReminderLogs.SubjectKey).Get()
		if _, err := w.env.System.ReminderLogs.Create(ctx, store.ReminderLogs.Create(
			store.ReminderLogs.UserID.Create(w.ana.ID),
			store.ReminderLogs.Kind.Create(kind),
			store.ReminderLogs.SubjectKey.Create(subject),
			store.ReminderLogs.ClaimedAt.Create(w.env.Clock.Now()),
		), store.ReminderLogs.Select(store.ReminderLogs.ID)); err != nil {
			t.Errorf("claim as another run: %v", err)
		}
	}
}
