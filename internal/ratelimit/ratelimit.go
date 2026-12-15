// Package ratelimit is an in-memory token bucket limiter keyed by client IP and route.
package ratelimit

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter allows n requests per period for each client IP and path.
type Limiter struct {
	n          float64
	per        time.Duration
	trustProxy bool
	now        func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

// New returns a Limiter. With trustProxy the client IP is the first
// X-Forwarded-For address, otherwise the connection address.
func New(n int, per time.Duration, trustProxy bool) *Limiter {
	return &Limiter{n: float64(n), per: per, trustProxy: trustProxy, now: time.Now, buckets: map[string]*bucket{}}
}

// Allow takes a token for key. When none is left it returns the time until one is.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: l.n, last: now}
		l.buckets[key] = b
	}
	b.tokens = math.Min(l.n, b.tokens+float64(now.Sub(b.last))/float64(l.per)*l.n)
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	return false, time.Duration((1 - b.tokens) / l.n * float64(l.per))
}

// sweep drops buckets idle for a full period: they have refilled completely, so a fresh one is equivalent.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < l.per {
		return
	}
	l.lastSweep = now
	for k, b := range l.buckets {
		if now.Sub(b.last) >= l.per {
			delete(l.buckets, k)
		}
	}
}

// Middleware limits requests whose path starts with prefix and answers 429 with Retry-After.
func (l *Limiter) Middleware(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, prefix) {
			next.ServeHTTP(w, r)
			return
		}
		ok, wait := l.Allow(l.clientIP(r) + " " + r.URL.Path)
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"too many requests"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (l *Limiter) clientIP(r *http.Request) string {
	if l.trustProxy {
		if first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
