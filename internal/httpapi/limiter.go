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
	anonymousInterval = 6 * time.Second
	AnonymousBurst    = 10
	oauthInterval     = 4 * time.Second
	oauthBurst        = 15

	registrationInterval = 15 * time.Minute
	registrationBurst    = 5
)

type clientBucket struct {
	bucket   *rate.Limiter
	lastSeen time.Time
}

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

func newAnonymousLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, anonymousInterval, AnonymousBurst)
}

func newOAuthLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, oauthInterval, oauthBurst)
}

func newRegistrationLimiter(clients clientResolver) *requestLimiter {
	return newRequestLimiter(clients, registrationInterval, registrationBurst)
}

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

func (l *requestLimiter) idleTimeout() time.Duration {
	return l.interval * time.Duration(l.burst)
}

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

func (l *requestLimiter) throttle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.admit(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}
