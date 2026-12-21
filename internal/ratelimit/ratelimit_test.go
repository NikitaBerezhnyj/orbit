package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newGroup(c *clock, n int, patterns ...string) *Group {
	g := NewGroup(n, time.Minute, patterns...)
	g.now = c.now
	return g
}

func serve(l *Limiter) func(method, addr, path string) *httptest.ResponseRecorder {
	h := l.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	return func(method, addr, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
}

func TestLimitsAndRefills(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	g := newGroup(c, 2, "/")
	for i := 0; i < 2; i++ {
		if ok, _ := g.Allow("k"); !ok {
			t.Fatalf("request %d denied", i)
		}
	}
	ok, wait := g.Allow("k")
	if ok || wait != 30*time.Second {
		t.Fatalf("ok=%v wait=%v, want denied and 30s", ok, wait)
	}
	c.t = c.t.Add(30 * time.Second)
	if ok, _ := g.Allow("k"); !ok {
		t.Fatal("one token should have refilled")
	}
	if ok, _ := g.Allow("k"); ok {
		t.Fatal("only one token should have refilled")
	}
}

func TestDefaultAuthLimit(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	do := serve(New(false, newGroup(c, 10, "/api/auth/")))
	for i := 0; i < 10; i++ {
		if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 200 {
			t.Fatalf("request %d denied", i)
		}
	}
	if do("POST", "1.1.1.1:2", "/api/auth/register").Code != 429 {
		t.Fatal("11th auth request from the same IP must be limited, whatever the port or route")
	}
	if do("POST", "2.2.2.2:1", "/api/auth/login").Code != 200 {
		t.Fatal("other IP has its own bucket")
	}
	if do("POST", "1.1.1.1:1", "/api/posts").Code != 200 {
		t.Fatal("paths outside the group are not limited")
	}
	c.t = c.t.Add(time.Minute)
	if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 200 {
		t.Fatal("bucket should refill")
	}
}

func TestChangedAndDisabledLimit(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	do := serve(New(false, newGroup(c, 2, "/api/auth/")))
	do("POST", "1.1.1.1:1", "/api/auth/login")
	do("POST", "1.1.1.1:1", "/api/auth/login")
	if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 429 {
		t.Fatal("changed limit of 2 not applied")
	}
	for _, g := range []*Group{newGroup(c, 0, "/api/auth/"), newGroup(c, -1, "/api/auth/")} {
		do := serve(New(false, g))
		for i := 0; i < 50; i++ {
			if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 200 {
				t.Fatal("n <= 0 must disable the group")
			}
		}
	}
}

func TestMethodAndSubtreePatterns(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	do := serve(New(false, newGroup(c, 1, "POST /api/records", "/api/files/")))
	if do("POST", "1.1.1.1:1", "/api/records").Code != 200 || do("POST", "1.1.1.1:1", "/api/records").Code != 429 {
		t.Fatal("method pattern must limit POST")
	}
	//lint:ignore SA4000 each call consumes one request of the rate limit
	if do("GET", "2.2.2.2:1", "/api/records").Code != 200 || do("GET", "2.2.2.2:1", "/api/records").Code != 200 {
		t.Fatal("method pattern must not limit GET")
	}
	if do("GET", "3.3.3.3:1", "/api/files/a/b").Code != 200 || do("PUT", "3.3.3.3:1", "/api/files/c").Code != 429 {
		t.Fatal("subtree pattern must cover every path and method below it")
	}
}

func TestOneBucketForDifferentIDs(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	do := serve(New(false, newGroup(c, 2, "GET /api/items/{id}")))
	do("GET", "1.1.1.1:1", "/api/items/1")
	do("GET", "1.1.1.1:1", "/api/items/2")
	if do("GET", "1.1.1.1:1", "/api/items/3").Code != 429 {
		t.Fatal("different ids must share one bucket")
	}
}

func TestRequestCountsInEveryMatchingGroup(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	auth := newGroup(c, 3, "/api/auth/")
	login := newGroup(c, 1, "POST /api/auth/login")
	do := serve(New(false, auth, login))
	if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 200 {
		t.Fatal("first request allowed")
	}
	if do("POST", "1.1.1.1:1", "/api/auth/login").Code != 429 {
		t.Fatal("login group must limit")
	}
	if auth.buckets["1.1.1.1"].tokens >= 2 {
		t.Fatal("request must count once in the auth group too")
	}
	if do("POST", "1.1.1.1:1", "/api/auth/register").Code != 200 {
		t.Fatal("other auth routes are only in the auth group")
	}
}

func TestInvalidPatternPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	NewGroup(5, time.Minute, "bad pattern {")
}

func TestRetryAfterHeader(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	do := serve(New(false, newGroup(c, 1, "/api/auth/")))
	do("POST", "1.1.1.1:1", "/api/auth/login")
	w := do("POST", "1.1.1.1:1", "/api/auth/login")
	if w.Code != 429 || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("code=%d Retry-After=%q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestProxyHeader(t *testing.T) {
	for _, trust := range []bool{false, true} {
		c := &clock{t: time.Unix(1000, 0)}
		h := New(trust, newGroup(c, 1, "/")).Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		do := func(xff string) int {
			r := httptest.NewRequest("POST", "/x", nil)
			r.RemoteAddr = "9.9.9.9:1"
			r.Header.Set("X-Forwarded-For", xff)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code
		}
		do("6.6.6.6, 7.7.7.7")
		got := do("6.6.6.6, 5.5.5.5")
		want := 429
		if trust {
			want = 200
		}
		if got != want {
			t.Fatalf("trust=%v: got %d, want %d", trust, got, want)
		}
		if trust && do("1.1.1.1, 7.7.7.7") != 429 {
			t.Fatal("last forwarded address must identify the client")
		}
		if trust && do("") != 200 {
			t.Fatal("empty header must fall back to the connection address")
		}
	}
}

func TestEvictsIdleBuckets(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	g := newGroup(c, 1, "/")
	for _, k := range []string{"a", "b", "c"} {
		g.Allow(k)
	}
	c.t = c.t.Add(2 * time.Minute)
	g.Allow("d")
	if len(g.buckets) != 1 {
		t.Fatalf("%d buckets left, want 1", len(g.buckets))
	}
}
