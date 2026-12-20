package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func (e *env) ticket(token string) string {
	e.t.Helper()
	code, out := e.do("POST", "/api/realtime/ticket", token, nil)
	if code != http.StatusOK || str(out, "ticket") == "" {
		e.t.Fatalf("ticket: %d %v", code, out)
	}
	return str(out, "ticket")
}

func (e *env) stream(query string) (int, string) {
	req := httptest.NewRequest("GET", "/api/realtime?"+query, nil)
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestTicketReplacesAuthorization(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		tk := e.ticket(str(out, "access_token"))
		if code, body := e.stream("ticket=" + tk); code != 200 || body != "a@x.io|user" {
			t.Fatalf("got %d %q", code, body)
		}
	})
}

func TestTicketIsSingleUse(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		tk := e.ticket(str(out, "access_token"))
		e.stream("ticket=" + tk)
		if code, _ := e.stream("ticket=" + tk); code != 401 {
			t.Fatalf("reuse: %d", code)
		}
		if code, _ := e.stream("ticket=nonsense"); code != 401 {
			t.Fatalf("unknown ticket: %d", code)
		}
	})
}

func TestTicketExpires(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		tk := e.ticket(str(out, "access_token"))
		e.now = e.now.Add(ticketTTL + time.Second)
		if code, _ := e.stream("ticket=" + tk); code != 401 {
			t.Fatalf("expired: %d", code)
		}
		tk = e.ticket(str(out, "access_token"))
		e.now = e.now.Add(ticketTTL - time.Second)
		if code, _ := e.stream("ticket=" + tk); code != 200 {
			t.Fatalf("fresh: %d", code)
		}
	})
}

func TestTicketDiesWithSession(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		tk := e.ticket(str(out, "access_token"))
		e.do("POST", "/api/auth/logout", "", map[string]any{"refresh_token": out["refresh_token"]})
		if code, _ := e.stream("ticket=" + tk); code != 401 {
			t.Fatalf("after logout: %d", code)
		}
		if code, _ := e.do("POST", "/api/realtime/ticket", str(out, "access_token"), nil); code != 401 {
			t.Fatalf("new ticket after logout: %d", code)
		}
	})
}

func TestTicketNeedsAuthentication(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		if code, _ := e.do("POST", "/api/realtime/ticket", "", nil); code != 401 {
			t.Fatalf("anonymous: %d", code)
		}
	})
}

func TestTicketMemoryIsBounded(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		token := str(out, "access_token")
		for range maxSessionTicket {
			e.ticket(token)
		}
		if code, _ := e.do("POST", "/api/realtime/ticket", token, nil); code != http.StatusTooManyRequests {
			t.Fatalf("over the per-session limit: %d", code)
		}
		e.now = e.now.Add(ticketTTL + time.Second)
		e.ticket(token)
		if n := len(e.svc.tickets.m); n != 1 {
			t.Fatalf("%d tickets kept, expired ones must be dropped", n)
		}

		var b ticketBox
		for i := range maxTickets + 5 {
			b.issue(ticket{session: string(rune(i)), expires: e.now.Add(time.Minute)}, e.now)
		}
		if len(b.m) != maxTickets {
			t.Fatalf("%d tickets, want at most %d", len(b.m), maxTickets)
		}
	})
}
