package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type env struct {
	t       *testing.T
	handler http.Handler
	files   *memFiles
	svc     *auth.Service
	records *Records
}

func newEnv(t *testing.T, s *store.Store, setup func(*Rules)) *env {
	return newEnvHooks(t, s, setup, func(*Hooks) {})
}

func newEnvHooks(t *testing.T, s *store.Store, setup func(*Rules), setupHooks func(*Hooks), extra ...*schema.Collection) *env {
	t.Helper()
	ctx := context.Background()
	users, err := auth.Users(nil)
	if err != nil {
		t.Fatal(err)
	}
	posts, err := schema.New("posts", schema.Fields{
		"title":    schema.String().Required(),
		"slug":     schema.String().Unique(),
		"owner_id": schema.String().Required(),
		"views":    schema.Int(),
		"live":     schema.Bool(),
		"secret":   schema.Password(),
	})
	if err != nil {
		t.Fatal(err)
	}
	roles := auth.Roles{Declared: []auth.Role{"admin", "user"}, Default: "user"}
	if _, err := roles.Sync(ctx, s); err != nil {
		t.Fatal(err)
	}
	cols := append([]*schema.Collection{users, posts}, extra...)
	if _, err := schema.Sync(ctx, s, cols); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(s, users, auth.Role("user"), strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	rules := NewRules()
	setup(rules)
	hooks := NewHooks()
	setupHooks(hooks)
	mux := http.NewServeMux()
	svc.Routes(mux)
	records := NewRecords(s, rules, hooks, cols...)
	files := &memFiles{m: map[string]string{}}
	records.Storage = files
	records.Routes(mux)
	svc.OnSessionEnd = records.Hub.CloseSession
	svc.OnUserDelete = records.DeleteUser
	return &env{t: t, handler: svc.Middleware(mux), files: files, svc: svc, records: records}
}

func (e *env) do(token, method, path, body string) (int, map[string]any) {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *env) register(email string) (token, id string) {
	e.t.Helper()
	code, out := e.do("", "POST", "/api/auth/register", fmt.Sprintf(`{"email":%q,"password":"correct horse"}`, email))
	if code != http.StatusCreated {
		e.t.Fatalf("register %d %v", code, out)
	}
	return out["access_token"].(string), out["user"].(map[string]any)["id"].(string)
}

func (e *env) post(token, owner, title string) string {
	e.t.Helper()
	code, out := e.do(token, "POST", "/api/collections/posts/records", fmt.Sprintf(`{"title":%q,"owner_id":%q}`, title, owner))
	if code != http.StatusCreated {
		e.t.Fatalf("create %d %v", code, out)
	}
	return out["id"].(string)
}

func ownerRules(r *Rules) {
	r.Set(Read, "posts", owner)
	r.Set(Update, "posts", owner)
	r.Set(Delete, "posts", owner)
	r.SetCreate("posts", func(c *Ctx) bool { return c.User != nil })
}

func titles(out map[string]any) []string {
	var ts []string
	for _, it := range out["items"].([]any) {
		ts = append(ts, it.(map[string]any)["title"].(string))
	}
	return ts
}

func TestListIsScopedToOwner(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		ta, a := e.register("a@example.com")
		tb, b := e.register("b@example.com")
		e.post(ta, a, "a1")
		e.post(ta, a, "a2")
		e.post(tb, b, "b1")

		_, out := e.do(ta, "GET", "/api/collections/posts/records", "")
		if got := strings.Join(titles(out), ","); got != "a1,a2" && got != "a2,a1" || out["total"] != float64(2) {
			t.Errorf("A saw %v total %v", got, out["total"])
		}
		_, out = e.do(tb, "GET", "/api/collections/posts/records", "")
		if got := titles(out); len(got) != 1 || got[0] != "b1" || out["total"] != float64(1) {
			t.Errorf("B saw %v total %v", got, out["total"])
		}
	})
}

func TestPaginationAndFilterTotals(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		ta, a := e.register("a@example.com")
		tb, b := e.register("b@example.com")
		for i := 1; i <= 5; i++ {
			e.post(ta, a, fmt.Sprintf("a%d", i))
		}
		e.post(tb, b, "b1")
		e.do(ta, "POST", "/api/collections/posts/records", fmt.Sprintf(`{"title":"x","owner_id":%q,"views":7}`, a))

		_, out := e.do(ta, "GET", "/api/collections/posts/records?sort=title&limit=2&offset=2", "")
		if got := strings.Join(titles(out), ","); got != "a3,a4" || out["total"] != float64(6) {
			t.Errorf("page %q total %v", got, out["total"])
		}
		_, out = e.do(ta, "GET", "/api/collections/posts/records?sort=-title&limit=2", "")
		if got := strings.Join(titles(out), ","); got != "x,a5" {
			t.Errorf("desc %q", got)
		}
		_, out = e.do(ta, "GET", "/api/collections/posts/records?views=7", "")
		if got := titles(out); len(got) != 1 || got[0] != "x" || out["total"] != float64(1) {
			t.Errorf("filter %v total %v", got, out["total"])
		}
		_, out = e.do(ta, "GET", "/api/collections/posts/records?owner_id="+b, "")
		if len(titles(out)) != 0 || out["total"] != float64(0) {
			t.Errorf("filter on foreign owner leaked: %v", out)
		}
		_, out = e.do(ta, "GET", "/api/collections/posts/records?limit=1000", "")
		if len(titles(out)) != 6 {
			t.Errorf("clamped limit: %v", titles(out))
		}
	})
}

func TestBadListParameters(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		ta, _ := e.register("a@example.com")
		for _, q := range []string{"limit=0", "limit=x", "offset=-1", "sort=nope", "sort=secret", "nope=1", "secret=1", "views=abc", "live=maybe"} {
			if code, _ := e.do(ta, "GET", "/api/collections/posts/records?"+q, ""); code != http.StatusBadRequest {
				t.Errorf("%s: status %d", q, code)
			}
		}
	})
}

func TestUpdateAndDeleteOutsideFilterAre404(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, ownerRules)
		ta, a := e.register("a@example.com")
		tb, _ := e.register("b@example.com")
		id := e.post(ta, a, "mine")
		path := "/api/collections/posts/records/" + id

		if code, _ := e.do(tb, "PATCH", path, `{"title":"hacked"}`); code != http.StatusNotFound {
			t.Errorf("patch status %d", code)
		}
		if code, _ := e.do(tb, "DELETE", path, ""); code != http.StatusNotFound {
			t.Errorf("delete status %d", code)
		}
		if code, _ := e.do(tb, "GET", path, ""); code != http.StatusNotFound {
			t.Errorf("get status %d", code)
		}
		if _, out := e.do(ta, "GET", path, ""); out["title"] != "mine" {
			t.Errorf("record changed: %v", out)
		}

		code, out := e.do(ta, "PATCH", path, `{"title":"edited","live":true}`)
		if code != http.StatusOK || out["title"] != "edited" || out["live"] != true {
			t.Errorf("owner patch %d %v", code, out)
		}
		if code, _ := e.do(ta, "DELETE", path, ""); code != http.StatusNoContent {
			t.Errorf("owner delete %d", code)
		}
		if code, _ := e.do(ta, "GET", path, ""); code != http.StatusNotFound {
			t.Errorf("deleted record status %d", code)
		}
	})
}

func TestDeniedAnonymousAndNoRule(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, func(r *Rules) {
			r.Set(Read, "posts", func(*Ctx) store.Filter { return nil })
			r.Set(Delete, "posts", func(*Ctx) store.Filter { return store.All() })
		})
		ta, a := e.register("a@example.com")
		for _, tc := range []struct {
			token, method, path string
			want                int
		}{
			{"", "GET", "/api/collections/posts/records", 401},
			{ta, "GET", "/api/collections/posts/records", 403},
			{ta, "GET", "/api/collections/posts/records/x", 403},
			{"", "POST", "/api/collections/posts/records", 401},
			{ta, "POST", "/api/collections/posts/records", 403},
			{"", "PATCH", "/api/collections/posts/records/x", 401},
			{ta, "PATCH", "/api/collections/posts/records/x", 403},
			{ta, "DELETE", "/api/collections/posts/records/x", 404},
			{ta, "GET", "/api/collections/nope/records", 404},
		} {
			if code, _ := e.do(tc.token, tc.method, tc.path, `{"title":"t","owner_id":"`+a+`"}`); code != tc.want {
				t.Errorf("%s %s token=%v: %d, want %d", tc.method, tc.path, tc.token != "", code, tc.want)
			}
		}
	})
}

func TestValidationAndConflict(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, func(r *Rules) {
			r.Set(Read, "posts", func(*Ctx) store.Filter { return store.All() })
			r.SetCreate("posts", func(*Ctx) bool { return true })
		})
		for _, body := range []string{`{}`, `{"title":"t","owner_id":"o","nope":1}`, `{"title":1,"owner_id":"o"}`, `[1]`, `nope`} {
			if code, _ := e.do("", "POST", "/api/collections/posts/records", body); code != http.StatusBadRequest {
				t.Errorf("%s: status %d", body, code)
			}
		}
		const ok = `{"title":"t","owner_id":"o","slug":"s"}`
		if code, _ := e.do("", "POST", "/api/collections/posts/records", ok); code != http.StatusCreated {
			t.Fatalf("create %d", code)
		}
		if code, _ := e.do("", "POST", "/api/collections/posts/records", ok); code != http.StatusConflict {
			t.Errorf("duplicate status %d", code)
		}
	})
}

func TestPasswordsNeverInOutput(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, func(r *Rules) {
			r.Set(Read, "posts", func(*Ctx) store.Filter { return store.All() })
			r.SetCreate("posts", func(*Ctx) bool { return true })
			r.Set(Read, "users", func(*Ctx) store.Filter { return store.All() })
		})
		e.register("a@example.com")
		code, out := e.do("", "POST", "/api/collections/posts/records", `{"title":"t","owner_id":"o","secret":"hunter2hunter2"}`)
		if _, has := out["secret"]; code != http.StatusCreated || has {
			t.Errorf("create returned %v", out)
		}
		id := out["id"].(string)
		_, out = e.do("", "GET", "/api/collections/posts/records/"+id, "")
		if _, has := out["secret"]; has {
			t.Errorf("get returned %v", out)
		}
		_, out = e.do("", "GET", "/api/collections/users/records", "")
		items := out["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("users: %v", out)
		}
		if _, has := items[0].(map[string]any)["password"]; has {
			t.Errorf("users list returned password: %v", items[0])
		}
	})
}

func TestVerifiedVisibleToRulesAndNotSettableByClients(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s, func(r *Rules) {
			r.SetCreate("posts", func(c *Ctx) bool { return c.User != nil && c.User.Verified })
			r.Set(Update, "users", func(c *Ctx) store.Filter { return store.Eq("id", c.User.ID) })
			r.Set(Read, "users", func(*Ctx) store.Filter { return store.All() })
			r.SetCreate("users", func(*Ctx) bool { return true })
		})
		token, id := e.register("a@example.com")
		body := fmt.Sprintf(`{"title":"t","owner_id":%q}`, id)
		if code, _ := e.do(token, "POST", "/api/collections/posts/records", body); code != http.StatusForbidden {
			t.Fatalf("unverified create: %d", code)
		}
		if code, _ := e.do(token, "PATCH", "/api/collections/users/records/"+id, `{"verified":true}`); code != http.StatusBadRequest {
			t.Fatalf("patch verified: %d", code)
		}
		if code, _ := e.do("", "POST", "/api/collections/users/records", `{"email":"b@example.com","password":"correct horse","role_id":"user","verified":true}`); code != http.StatusBadRequest {
			t.Fatalf("create verified: %d", code)
		}
		if code, _ := e.do(token, "POST", "/api/collections/posts/records", body); code != http.StatusForbidden {
			t.Fatalf("still unverified: %d", code)
		}
		if err := s.Exec(context.Background(), `UPDATE users SET verified = ? WHERE id = ?`, true, id); err != nil {
			t.Fatal(err)
		}
		if code, out := e.do(token, "POST", "/api/collections/posts/records", body); code != http.StatusCreated {
			t.Fatalf("verified create: %d %v", code, out)
		}
	})
}
