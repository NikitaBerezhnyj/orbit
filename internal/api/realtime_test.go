package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type sseEvent struct {
	Name       string
	Collection string
	Record     map[string]any
}

type stream struct {
	t      *testing.T
	events chan sseEvent
	lines  chan string
	closed chan struct{}
	cancel context.CancelFunc
}

func (e *env) server() *httptest.Server {
	srv := httptest.NewServer(e.handler)
	e.t.Cleanup(srv.Close)
	return srv
}

func (e *env) subscribe(srv *httptest.Server, token, query string) *stream {
	e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	e.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/realtime?"+query, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		e.t.Fatalf("subscribe: status %d", resp.StatusCode)
	}
	st := &stream{t: e.t, events: make(chan sseEvent, 100), lines: make(chan string, 100), closed: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(st.closed)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		var name string
		for sc.Scan() {
			line := sc.Text()
			st.lines <- line
			switch {
			case strings.HasPrefix(line, "event: "):
				name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev := sseEvent{Name: name}
				var body struct {
					Collection string         `json:"collection"`
					Record     map[string]any `json:"record"`
				}
				json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &body)
				ev.Collection, ev.Record = body.Collection, body.Record
				st.events <- ev
			}
		}
	}()
	return st
}

func (st *stream) next() sseEvent {
	st.t.Helper()
	select {
	case ev := <-st.events:
		return ev
	case <-time.After(5 * time.Second):
		st.t.Fatal("no event arrived")
		return sseEvent{}
	}
}

func (st *stream) waitClosed() {
	st.t.Helper()
	select {
	case <-st.closed:
	case <-time.After(5 * time.Second):
		st.t.Fatal("stream did not close")
	}
}

func allowRead(r *Rules) {
	r.Set(Read, "posts", func(*Ctx) store.Filter { return store.All() })
	r.Set(Update, "posts", func(*Ctx) store.Filter { return store.All() })
	r.Set(Delete, "posts", func(*Ctx) store.Filter { return store.All() })
	r.SetCreate("posts", func(*Ctx) bool { return true })
}

func TestRealtimeEventsForAnonymousSubscriber(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, allowRead)
		srv := e.server()
		st := e.subscribe(srv, "", "collections=posts")

		id := e.post("", "o", "first")
		ev := st.next()
		if ev.Name != "create" || ev.Collection != "posts" || ev.Record["id"] != id || ev.Record["title"] != "first" {
			t.Fatalf("create event %+v", ev)
		}
		if _, ok := ev.Record["secret"]; ok {
			t.Error("event leaks a password field")
		}

		if code, out := e.do("", "PATCH", "/api/collections/posts/records/"+id, `{"title":"second"}`); code != 200 {
			t.Fatalf("patch %d %v", code, out)
		}
		ev = st.next()
		if ev.Name != "update" || ev.Record["id"] != id || ev.Record["title"] != "second" {
			t.Fatalf("update event %+v", ev)
		}

		if code, _ := e.do("", "DELETE", "/api/collections/posts/records/"+id, ""); code != 204 {
			t.Fatalf("delete %d", code)
		}
		ev = st.next()
		if ev.Name != "delete" || ev.Collection != "posts" || len(ev.Record) != 1 || ev.Record["id"] != id {
			t.Fatalf("delete event %+v, want the id only", ev)
		}
	})
}

func TestRealtimeRuleHidesRecordFromOtherSubscriber(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		srv := e.server()
		ta, a := e.register("a@example.com")
		tb, b := e.register("b@example.com")
		sa := e.subscribe(srv, ta, "collections=posts")
		sb := e.subscribe(srv, tb, "collections=posts")

		id := e.post(ta, a, "mine")
		if ev := sa.next(); ev.Name != "create" || ev.Record["id"] != id {
			t.Fatalf("owner got %+v", ev)
		}
		e.do(ta, "PATCH", "/api/collections/posts/records/"+id, `{"title":"edited"}`)
		sa.next()
		e.do(ta, "DELETE", "/api/collections/posts/records/"+id, "")
		if ev := sa.next(); ev.Name != "delete" {
			t.Fatalf("owner got %+v", ev)
		}

		bid := e.post(tb, b, "theirs")
		if ev := sb.next(); ev.Record["id"] != bid {
			t.Fatalf("b's first event is %+v, want only its own record", ev)
		}
		select {
		case ev := <-sa.events:
			t.Fatalf("a saw b's record: %+v", ev)
		case <-time.After(100 * time.Millisecond):
		}
	})
}

func TestRealtimeRolledBackWriteSendsNothing(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		deny := func(c *Ctx, rec *store.Record) error {
			if rec.String("title") == "bad" {
				return errors.New("nope")
			}
			return nil
		}
		e := newEnvHooks(t, s, allowRead, func(h *Hooks) {
			h.Add(BeforeCreate, "posts", deny)
			h.Add(BeforeUpdate, "posts", deny)
			h.Add(BeforeDelete, "posts", func(c *Ctx, rec *store.Record) error {
				if rec.String("title") == "keep" {
					return errors.New("nope")
				}
				return nil
			})
		})
		srv := e.server()
		keep := e.post("", "o", "keep")
		st := e.subscribe(srv, "", "collections=posts")

		if code, _ := e.do("", "POST", "/api/collections/posts/records", `{"title":"bad","owner_id":"o"}`); code != 400 {
			t.Fatalf("create code %d", code)
		}
		if code, _ := e.do("", "PATCH", "/api/collections/posts/records/"+keep, `{"title":"bad"}`); code != 400 {
			t.Fatalf("update code %d", code)
		}
		if code, _ := e.do("", "DELETE", "/api/collections/posts/records/"+keep, ""); code != 400 {
			t.Fatalf("delete code %d", code)
		}
		id := e.post("", "o", "fine")
		if ev := st.next(); ev.Record["id"] != id {
			t.Fatalf("first event is %+v, want the committed write", ev)
		}
	})
}

func TestRealtimeRejectsBadSubscriptions(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, func(r *Rules) {
			allowRead(r)
			r.Set(Read, "users", func(c *Ctx) store.Filter { return nil })
		})
		for query, want := range map[string]int{
			"":                      400,
			"collections=":          400,
			"collections=posts,nope": 400,
			"collections=users":     401,
		} {
			if code, _ := e.do("", "GET", "/api/realtime?"+query, ""); code != want {
				t.Errorf("%q: %d, want %d", query, code, want)
			}
		}
		token, _ := e.register("a@example.com")
		if code, _ := e.do(token, "GET", "/api/realtime?collections=users", ""); code != 403 {
			t.Errorf("authenticated denial: %d, want 403", code)
		}
	})
}

func TestRealtimeEndsWithSession(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, allowRead)
		srv := e.server()
		code, out := e.do("", "POST", "/api/auth/register", `{"email":"a@example.com","password":"correct horse"}`)
		if code != 201 {
			t.Fatal(code, out)
		}
		st := e.subscribe(srv, out["access_token"].(string), "collections=posts")
		other := e.subscribe(srv, "", "collections=posts")
		body := fmt.Sprintf(`{"refresh_token":%q}`, out["refresh_token"])
		if code, _ := e.do("", "POST", "/api/auth/logout", body); code != 204 {
			t.Fatalf("logout %d", code)
		}
		st.waitClosed()
		select {
		case <-other.closed:
			t.Fatal("logout closed an unrelated stream")
		default:
		}
	})
}

func TestRealtimeEndsWhenTokenExpires(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, allowRead)
		srv := e.server()
		e.svc.AccessTTL = 1 * time.Second
		token, _ := e.register("a@example.com")
		st := e.subscribe(srv, token, "collections=posts")
		st.waitClosed()
	})
}

func TestRealtimeKeepAliveAndDisconnect(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, allowRead)
		e.records.keepAlive = 20 * time.Millisecond
		srv := e.server()
		st := e.subscribe(srv, "", "collections=posts")
		for {
			select {
			case l := <-st.lines:
				if strings.HasPrefix(l, ":") {
					goto seen
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no keep-alive comment")
			}
		}
	seen:
		st.cancel()
		st.waitClosed()
		deadline := time.Now().Add(5 * time.Second)
		for {
			n := e.records.Hub.Len()
			if n == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d subscribers left after the client left", n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}

func TestRealtimeTicketStreamKeepsUserRules(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		srv := e.server()
		ta, a := e.register("a@example.com")
		tb, b := e.register("b@example.com")
		_, out := e.do(ta, "POST", "/api/realtime/ticket", "")
		ticket, _ := out["ticket"].(string)
		st := e.subscribe(srv, "", "collections=posts&ticket="+ticket)

		e.post(tb, b, "theirs")
		id := e.post(ta, a, "mine")
		if ev := st.next(); ev.Record["id"] != id {
			t.Fatalf("ticket stream got %+v, want only the owner's record", ev)
		}
	})
}

func TestRealtimeTicketEndsStreamOnLogout(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, allowRead)
		srv := e.server()
		code, reg := e.do("", "POST", "/api/auth/register", `{"email":"a@example.com","password":"correct horse"}`)
		if code != http.StatusCreated {
			t.Fatalf("register %d", code)
		}
		_, out := e.do(reg["access_token"].(string), "POST", "/api/realtime/ticket", "")
		st := e.subscribe(srv, "", "collections=posts&ticket="+out["ticket"].(string))
		e.do("", "POST", "/api/auth/logout", fmt.Sprintf(`{"refresh_token":%q}`, reg["refresh_token"]))
		st.waitClosed()
	})
}
