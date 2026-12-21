// Package ratelimit is an in-memory token bucket limiter keyed by client IP and group.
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

// Group allows n requests per period for each client IP among the requests matching its patterns.
type Group struct {
	n       float64
	per     time.Duration
	matcher *http.ServeMux
	now     func() time.Time

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

// NewGroup returns a Group for net/http patterns. It panics on an invalid pattern, like http.ServeMux.
func NewGroup(n int, per time.Duration, patterns ...string) *Group {
	m := http.NewServeMux()
	for _, p := range patterns {
		m.HandleFunc(p, func(http.ResponseWriter, *http.Request) {})
	}
	return &Group{n: float64(n), per: per, matcher: m, now: time.Now, buckets: map[string]*bucket{}}
}

func (g *Group) enabled() bool { return g.n > 0 && g.per > 0 }

func (g *Group) matches(r *http.Request) bool {
	_, pattern := g.matcher.Handler(r)
	return pattern != ""
}

// Limiter applies groups to requests. With trustProxy the client IP is the last
// X-Forwarded-For address (added by the nearest proxy), otherwise the connection address.
type Limiter struct {
	groups     []*Group
	trustProxy bool
}

func New(trustProxy bool, groups ...*Group) *Limiter {
	return &Limiter{groups: groups, trustProxy: trustProxy}
}

// Allow takes a token for key. When none is left it returns the time until one is.
func (l *Group) Allow(key string) (bool, time.Duration) {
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
func (l *Group) sweep(now time.Time) {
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

// Middleware counts a request once in every enabled group it matches and answers 429 with Retry-After when one is exhausted.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ""
		for _, g := range l.groups {
			if !g.enabled() || !g.matches(r) {
				continue
			}
			if ip == "" {
				ip = l.clientIP(r)
			}
			if ok, wait := g.Allow(ip); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"error":"too many requests"}`))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (l *Limiter) clientIP(r *http.Request) string {
	if l.trustProxy {
		xff := r.Header.Get("X-Forwarded-For")
		if last := strings.TrimSpace(xff[strings.LastIndexByte(xff, ',')+1:]); last != "" {
			return last
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
