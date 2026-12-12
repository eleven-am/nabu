package server

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/server/servertest"
)

func TestATabCanHoldEveryLiveQueryOfTheBusiestPages(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), newLogger(&servertest.LogBuffer{}), servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })

	if got := p.app.EventLimits().MaxSubscriptionsPerConnection; got != liveQueriesPerTab {
		t.Fatalf("a tab may hold %d live queries, want %d", got, liveQueriesPerTab)
	}
}

func TestEveryLiveQueryRechecksItsSignInEachMinute(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test")
	p, err := open(context.Background(), loadConfig(t, env), newLogger(&servertest.LogBuffer{}), servertest.Bundle())
	if err != nil {
		t.Fatalf("open process: %v", err)
	}
	t.Cleanup(func() { _ = p.close() })

	if got := p.app.EventLimits().RevalidateEvery; got != time.Minute {
		t.Fatalf("live queries recheck their sign-in every %s, want every minute", got)
	}
}
