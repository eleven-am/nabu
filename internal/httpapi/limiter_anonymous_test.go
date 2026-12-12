package httpapi

import (
	"net/netip"
	"testing"
	"time"
)

const (
	anonymousRequestsPerPageLoad = 2
	anonymousRequestsPerSignIn   = 1
)

func anonymousLimiterAt(now *time.Time) *requestLimiter {
	limiter := newAnonymousLimiter(clientResolver{})
	limiter.now = func() time.Time { return *now }
	return limiter
}

func TestSignedOutPageLoadsAndSignInStayWithinTheAnonymousBurst(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	limiter := anonymousLimiterAt(&now)
	client := netip.MustParseAddr("198.51.100.1")

	requests := 3*anonymousRequestsPerPageLoad + anonymousRequestsPerSignIn
	for i := range requests {
		if !limiter.allow(client) {
			t.Fatalf("request %d of %d within a few seconds was limited", i+1, requests)
		}
		now = now.Add(500 * time.Millisecond)
	}
}

func TestAnonymousBurstIsEnforcedAndRefillsEverySixSeconds(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	limiter := anonymousLimiterAt(&now)
	client := netip.MustParseAddr("198.51.100.1")

	for i := range 10 {
		if !limiter.allow(client) {
			t.Fatalf("request %d of the burst was limited", i+1)
		}
	}
	if limiter.allow(client) {
		t.Fatal("the 11th immediate anonymous request was allowed")
	}

	now = now.Add(6 * time.Second)
	if !limiter.allow(client) {
		t.Fatal("no token was refilled after 6 seconds")
	}
	if limiter.allow(client) {
		t.Fatal("more than one token was refilled after 6 seconds")
	}
}
