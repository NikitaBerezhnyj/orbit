package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTest(n int, trust bool) (*Limiter, *clock) {
	c := &clock{t: time.Unix(1000, 0)}
	l := New(n, time.Minute, trust)
	l.now = c.now
	return l, c
}

func TestLimitsAndRefills(t *testing.T) {
	l, c := newTest(2, false)
	for i := 0; i < 2; i++ {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatalf("request %d denied", i)
		}
	}
	ok, wait := l.Allow("k")
	if ok || wait != 30*time.Second {
		t.Fatalf("ok=%v wait=%v, want denied and 30s", ok, wait)
	}
	c.t = c.t.Add(30 * time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("one token should have refilled")
	}
	if ok, _ := l.Allow("k"); ok {
		t.Fatal("only one token should have refilled")
	}
}

func TestKeysAreSeparate(t *testing.T) {
	l, _ := newTest(1, false)
	h := l.Middleware("/api/auth/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	do := func(addr, path string) int {
		r := httptest.NewRequest("POST", path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if do("1.1.1.1:1", "/api/auth/login") != 200 || do("1.1.1.1:2", "/api/auth/login") != 429 {
		t.Fatal("same IP and route must share a bucket regardless of port")
	}
	if do("1.1.1.1:1", "/api/auth/register") != 200 {
		t.Fatal("other route must have its own bucket")
	}
	if do("2.2.2.2:1", "/api/auth/login") != 200 {
		t.Fatal("other IP must have its own bucket")
	}
	if do("1.1.1.1:1", "/api/posts") != 200 || do("1.1.1.1:1", "/api/posts") != 200 {
		t.Fatal("paths outside the prefix are not limited")
	}
}

func TestRetryAfterHeader(t *testing.T) {
	l, _ := newTest(1, false)
	h := l.Middleware("/api/auth/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	var w *httptest.ResponseRecorder
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
	}
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("code=%d Retry-After=%q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestProxyHeader(t *testing.T) {
	for _, trust := range []bool{false, true} {
		l, _ := newTest(1, trust)
		h := l.Middleware("/", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		do := func(xff string) int {
			r := httptest.NewRequest("POST", "/x", nil)
			r.RemoteAddr = "9.9.9.9:1"
			r.Header.Set("X-Forwarded-For", xff)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code
		}
		do("1.1.1.1, 9.9.9.9")
		got := do("2.2.2.2, 9.9.9.9")
		want := 429
		if trust {
			want = 200
		}
		if got != want {
			t.Fatalf("trust=%v: got %d, want %d", trust, got, want)
		}
		if trust && do("1.1.1.1") != 429 {
			t.Fatal("first forwarded address must identify the client")
		}
	}
}

func TestEvictsIdleBuckets(t *testing.T) {
	l, c := newTest(1, false)
	for _, k := range []string{"a", "b", "c"} {
		l.Allow(k)
	}
	c.t = c.t.Add(2 * time.Minute)
	l.Allow("d")
	if len(l.buckets) != 1 {
		t.Fatalf("%d buckets left, want 1", len(l.buckets))
	}
}
