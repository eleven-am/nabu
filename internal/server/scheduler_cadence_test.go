package server

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/store"
)

type steppedClock struct{ at time.Time }

func (c *steppedClock) now() time.Time { return c.at }

func countingRun(runs *int) func(context.Context) error {
	return func(context.Context) error {
		*runs++
		return nil
	}
}

func TestEveryWaitsItsIntervalOnTheProcessClock(t *testing.T) {
	clock := &steppedClock{at: time.Date(2026, time.December, 7, 9, 0, 0, 0, time.UTC)}
	runs := 0
	task := every(clock.now, time.Hour, countingRun(&runs))

	for _, step := range []time.Duration{0, 59 * time.Minute, time.Minute} {
		clock.at = clock.at.Add(step)
		if err := task(context.Background()); err != nil {
			t.Fatalf("task: %v", err)
		}
	}

	if runs != 2 {
		t.Fatalf("ran %d times, want once at start and once when the hour on the process clock has passed", runs)
	}
}

func TestTheReminderScanRunsOnEveryApplicationDayEvenWhenTheTickDriftsPastMidnight(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatalf("load Europe/Paris: %v", err)
	}
	clock := &steppedClock{at: time.Date(2026, time.December, 6, 23, 59, 30, 0, paris)}
	runs := 0
	task := oncePerApplicationDay(store.Dependencies{Now: clock.now, Zone: paris}, countingRun(&runs))

	for _, step := range []time.Duration{0, time.Minute, time.Minute, 24 * time.Hour} {
		clock.at = clock.at.Add(step)
		if err := task(context.Background()); err != nil {
			t.Fatalf("task: %v", err)
		}
	}

	if runs != 3 {
		t.Fatalf("ran %d times, want Sunday, Monday just after midnight, and Tuesday", runs)
	}
}
