package httpapi

import (
	"net/netip"
	"testing"
	"time"
)

func TestIdleClientsAreEvictedAndActiveClientsAreKept(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	limiter := newRequestLimiter(clientResolver{}, time.Second, 4)
	limiter.now = func() time.Time { return now }
	idle := netip.MustParseAddr("198.51.100.1")
	active := netip.MustParseAddr("198.51.100.2")
	limiter.allow(idle)
	limiter.allow(active)

	now = now.Add(limiter.idleTimeout() / 2)
	limiter.allow(active)
	now = now.Add(limiter.idleTimeout())
	limiter.allow(active)

	if _, kept := limiter.buckets[idle]; kept {
		t.Fatal("an idle client's bucket outlived the idle timeout")
	}
	if _, kept := limiter.buckets[active]; !kept {
		t.Fatal("an active client's bucket was evicted")
	}
	if len(limiter.buckets) != 1 {
		t.Fatalf("limiter holds %d buckets, want 1", len(limiter.buckets))
	}
}
