package storetest

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/events"
)

// AwaitPublishedEvents waits for the running publisher to acknowledge the
// fixture's outbox. It polls through a separate read-only connection and allows
// time for an expired publisher lease to be reclaimed.
func AwaitPublishedEvents(t testing.TB, env *Env) {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+env.DatabasePath+"?mode=ro")
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	limit := 2 * env.App.EventLimits().LeaseDuration
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		states := undeliveredOutboxStates(t, ctx, raw)
		if len(states) == 0 {
			return
		}
		for _, state := range states {
			if state.status == events.DeliveryBlocked || state.status == events.DeliveryRetired {
				t.Fatalf("fixture outbox cannot drain: %+v", states)
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("fixture outbox still has undelivered events after %s: %+v", limit, states)
		case <-ticker.C:
		}
	}
}

type outboxState struct {
	status     events.DeliveryStatus
	failure    events.DeliveryFailureCode
	causations int
}

func undeliveredOutboxStates(t testing.TB, ctx context.Context, raw *sql.DB) []outboxState {
	t.Helper()
	rows, err := raw.QueryContext(ctx, `SELECT COALESCE(d.status, 'pending'), COALESCE(d.last_failure_code, ''), COUNT(DISTINCT o.causation_id)
		FROM _golem_outbox AS o LEFT JOIN _golem_outbox_delivery AS d ON d.causation_id = o.causation_id
		WHERE COALESCE(d.status, 'pending') <> 'delivered' GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		t.Fatalf("read fixture outbox delivery states: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var states []outboxState
	for rows.Next() {
		var state outboxState
		if err := rows.Scan(&state.status, &state.failure, &state.causations); err != nil {
			t.Fatalf("read fixture outbox delivery state: %v", err)
		}
		states = append(states, state)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list fixture outbox delivery states: %v", err)
	}
	return states
}
