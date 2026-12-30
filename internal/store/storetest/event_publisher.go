package storetest

import (
	"context"
	"testing"
)

// AwaitPublishedEvents waits for the running publisher to acknowledge events
// committed before the wait began. Tests can wait separately for subscriber receipt.
func AwaitPublishedEvents(t testing.TB, env *Env) {
	t.Helper()
	limit := 2 * env.App.EventLimits().LeaseDuration
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	if err := env.App.WaitForEventDelivery(ctx); err != nil {
		t.Fatalf("wait up to %s for fixture event delivery: %v", limit, err)
	}
}
