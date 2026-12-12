package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/eleven-am/nabu/internal/httpapi"
)

func (f *fixture) anonymousFrom(peer, forwardedFor string) int {
	f.t.Helper()
	request := httptest.NewRequestWithContext(f.t.Context(), http.MethodPost, "/graphql", nil)
	request.RemoteAddr = peer
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	return recorder.Code
}

func (f *fixture) exhaustAnonymousBurst(peer, forwardedFor string) {
	f.t.Helper()
	for range 20 {
		f.anonymousFrom(peer, forwardedFor)
	}
}

func trustingProxies(prefixes ...string) fixtureOption {
	return func(config *httpapi.Config) {
		for _, prefix := range prefixes {
			config.TrustedProxies = append(config.TrustedProxies, netip.MustParsePrefix(prefix))
		}
	}
}

func TestThrottlingOneClientDoesNotThrottleAnother(t *testing.T) {
	f := newFixture(t)
	f.exhaustAnonymousBurst("198.51.100.1:4000", "")

	if status := f.anonymousFrom("198.51.100.1:4001", ""); status != http.StatusTooManyRequests {
		t.Fatalf("flooding client status = %d, want 429", status)
	}
	if status := f.anonymousFrom("198.51.100.2:4000", ""); status == http.StatusTooManyRequests {
		t.Fatal("a second client was throttled by the first client's flood")
	}
}

func TestSpoofedForwardedForFromAnUntrustedPeerIsIgnored(t *testing.T) {
	f := newFixture(t, trustingProxies("10.0.0.0/8"))
	var status int
	for i := range 20 {
		status = f.anonymousFrom("198.51.100.1:4000", fmt.Sprintf("203.0.113.%d", i+1))
	}

	if status != http.StatusTooManyRequests {
		t.Fatalf("rotating X-Forwarded-For from an untrusted peer escaped the limit: status %d, want 429", status)
	}
}

func TestTrustedProxyForwardingTwoClientsGivesThemSeparateBuckets(t *testing.T) {
	f := newFixture(t, trustingProxies("10.0.0.0/8"))
	f.exhaustAnonymousBurst("10.0.0.1:4000", "203.0.113.7")

	if status := f.anonymousFrom("10.0.0.1:4000", "203.0.113.7"); status != http.StatusTooManyRequests {
		t.Fatalf("forwarded client status = %d, want 429", status)
	}
	if status := f.anonymousFrom("10.0.0.1:4000", "203.0.113.8"); status == http.StatusTooManyRequests {
		t.Fatal("a second forwarded client shared the first client's bucket")
	}
}

func TestTheRightMostUntrustedForwardedHopIsTheClient(t *testing.T) {
	f := newFixture(t, trustingProxies("10.0.0.0/8"))
	f.exhaustAnonymousBurst("10.0.0.1:4000", "192.0.2.99, 203.0.113.7, 10.0.0.2")

	if status := f.anonymousFrom("10.0.0.1:4000", "192.0.2.55, 203.0.113.7"); status != http.StatusTooManyRequests {
		t.Fatalf("a forged left-most hop changed the client identity: status %d, want 429", status)
	}
}

func TestMalformedForwardedForFromATrustedProxyIsRejected(t *testing.T) {
	f := newFixture(t, trustingProxies("10.0.0.0/8"))

	for _, forwarded := range []string{"not-an-ip", "203.0.113.7, ", "203.0.113.7,,10.0.0.2"} {
		if status := f.anonymousFrom("10.0.0.1:4000", forwarded); status != http.StatusBadRequest {
			t.Fatalf("X-Forwarded-For %q status = %d, want 400", forwarded, status)
		}
	}
}

func TestRotatingAddressesWithinOneIPv6SubscriberShareABucket(t *testing.T) {
	f := newFixture(t)
	var status int
	for i := range 20 {
		status = f.anonymousFrom(fmt.Sprintf("[2001:db8:1:2::%x]:4000", i+1), "")
	}

	if status != http.StatusTooManyRequests {
		t.Fatalf("rotating addresses inside one /64 escaped the limit: status %d, want 429", status)
	}
	if status := f.anonymousFrom("[2001:db8:1:3::1]:4000", ""); status == http.StatusTooManyRequests {
		t.Fatal("a different /64 was throttled by another subscriber's flood")
	}
}
