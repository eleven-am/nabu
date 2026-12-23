package httpapi

import (
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// Each limiter sustains one request per interval and admits up to burst
	// requests at once.
	anonymousInterval = 6 * time.Second
	// AnonymousBurst is how many unauthenticated requests one client may make at once.
	AnonymousBurst = 10
	oauthInterval  = 4 * time.Second
	oauthBurst     = 15

	registrationInterval = 15 * time.Minute
	registrationBurst    = 5
)

// clientBucket is one client's token bucket and when it was last used.
type clientBucket struct {
	bucket   *rate.Limiter
	lastSeen time.Time
}

// requestLimiter limits requests per client address with token buckets. It is
// safe for concurrent use; buckets of idle clients are discarded.
type requestLimiter struct {
	clients    clientResolver
	interval   time.Duration
	burst      int
	retryAfter int
	now        func() time.Time

	mu        sync.Mutex
	buckets   map[netip.Addr]*clientBucket
	lastSweep time.Time
}

// newRequestLimiter builds a limiter admitting one request per interval with the given burst.
func newRequestLimiter(clients clientResolver, interval time.Duration, burst int) *requestLimiter {
	return &requestLimiter{
		clients:    clients,
		interval:   interval,
		burst:      burst,
		retryAfter: int(interval / time.Second),
		now:        time.Now,
		buckets:    make(map[netip.Addr]*clientBucket),
	}
}

// newAnonymousLimiter builds the limiter for unauthenticated requests.
func newAnonymousLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, anonymousInterval, AnonymousBurst)
}

// newOAuthLimiter builds the limiter for OAuth endpoints.
func newOAuthLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, oauthInterval, oauthBurst)
}

// newRegistrationLimiter builds the limiter for account and client registration.
func newRegistrationLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, registrationInterval, registrationBurst)
}

// admit decides whether the request may proceed. It answers 400 when the client
// address is invalid and 429 with Retry-After when the client's bucket is empty,
// and returns false in both cases.
func (l *requestLimiter) admit(w http.ResponseWriter, r *http.Request) bool {
	client, err := l.clients.resolve(r)
	if err != nil {
		http.Error(w, "invalid client address", http.StatusBadRequest)
		return false
	}
	if l.allow(client) {
		return true
	}
	w.Header().Set("Retry-After", strconv.Itoa(l.retryAfter))
	http.Error(w, "too many requests", http.StatusTooManyRequests)
	return false
}

// allow takes one token from the client's bucket, creating it on first use.
func (l *requestLimiter) allow(client netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.evictIdle(now)
	entry, ok := l.buckets[client]
	if !ok {
		entry = &clientBucket{bucket: rate.NewLimiter(rate.Every(l.interval), l.burst)}
		l.buckets[client] = entry
	}
	entry.lastSeen = now
	return entry.bucket.AllowN(now, 1)
}

// idleTimeout is how long a client may be silent before its bucket is discarded.
func (l *requestLimiter) idleTimeout() time.Duration {
	return l.interval * time.Duration(l.burst)
}

// evictIdle discards the buckets of idle clients, at most once per idle timeout.
func (l *requestLimiter) evictIdle(now time.Time) {
	if now.Sub(l.lastSweep) < l.idleTimeout() {
		return
	}
	l.lastSweep = now
	for client, entry := range l.buckets {
		if now.Sub(entry.lastSeen) >= l.idleTimeout() {
			delete(l.buckets, client)
		}
	}
}

// throttle is middleware that runs next only for requests admitted by the limiter.
func (l *requestLimiter) throttle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.admit(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}
