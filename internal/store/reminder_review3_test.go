package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func reminderLogWrites(t *testing.T, env *storetest.Env, statement string) {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+env.DatabasePath)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func TestAReminderWhoseLogFailedIsNotEmailedTwice(t *testing.T) {
	world := newReminderWorld(t)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := queue.Job[store.ReminderPayload]{Payload: store.ReminderPayload{UserID: world.ana.ID.String(), Kind: store.ReminderConsentEnding, SubjectKey: sessionID.String()}}
	reminderLogWrites(t, world.env, `CREATE TRIGGER "block_reminder_log" BEFORE INSERT ON "reminder_logs" BEGIN SELECT RAISE(ABORT, 'reminder log blocked'); END`)

	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err == nil {
		t.Fatal("the reminder ran although its log could not be written")
	}
	reminderLogWrites(t, world.env, `DROP TRIGGER "block_reminder_log"`)
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("retry: %v", err)
	}

	time.Sleep(mailQuietSpan)
	if delivered := len(world.server.Messages()); delivered != 1 {
		t.Fatalf("%d emails, want the reminder delivered exactly once", delivered)
	}
	if logged := world.loggedReminders(t); logged != 1 {
		t.Fatalf("%d reminders logged, want 1", logged)
	}
}

func TestAReminderInterruptedByShutdownIsSentOnTheNextRun(t *testing.T) {
	shutdown, stop := context.WithCancel(context.Background())
	defer stop()
	world := newReminderWorld(t, smtpfake.OnConnect(stop), smtpfake.RejectRecipients(451, "try again later"))
	admin := world.env.AddUser(t, "second-admin", store.RoleAdmin)
	sessionID := addSession(t, world.env, world.ana, "Revolut", world.env.Clock.Now().Add(36*time.Hour), store.SessionActive)
	job := queue.Job[store.ReminderPayload]{Payload: store.ReminderPayload{UserID: world.ana.ID.String(), Kind: store.ReminderConsentEnding, SubjectKey: sessionID.String()}}

	if err := store.RunReminder(shutdown, world.env.System, world.env.Deps, job); err == nil {
		t.Fatal("the interrupted reminder reported success")
	}
	if logged := world.loggedReminders(t); logged != 0 {
		t.Fatalf("%d reminders still claimed after the interrupted send, want the claim released", logged)
	}

	healthy := smtpfake.New(t)
	world.env.ConfigureMail(t, admin, healthy)
	if err := store.RunReminder(context.Background(), world.env.System, world.env.Deps, job); err != nil {
		t.Fatalf("next run: %v", err)
	}
	awaitMessages(t, healthy, 1)
}
