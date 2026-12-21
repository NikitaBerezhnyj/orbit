package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type env struct {
	t   *testing.T
	svc *Service
	srv http.Handler
	now time.Time
}

func newEnv(t *testing.T, s *store.Store) *env {
	t.Helper()
	setup(t, s, nil)
	roles := Roles{Declared: []Role{"admin", "user"}, Default: "user"}
	if _, err := roles.Sync(ctx, s); err != nil {
		t.Fatal(err)
	}
	users, _ := Users(nil)
	svc, err := NewService(s, users, "user", strings.Repeat("k", 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Init(ctx); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, svc: svc, now: time.Now()}
	svc.now = func() time.Time { return e.now }
	mux := http.NewServeMux()
	svc.Routes(mux)
	whoami := func(w http.ResponseWriter, r *http.Request) {
		if u := FromContext(r.Context()); u != nil {
			w.Write([]byte(u.Email + "|" + string(u.Role)))
			return
		}
		w.Write([]byte("anonymous"))
	}
	mux.HandleFunc("GET /whoami", whoami)
	mux.HandleFunc("GET /api/realtime", whoami)
	e.srv = svc.Middleware(mux)
	return e
}

func (e *env) do(method, path, token string, body any) (int, map[string]any) {
	e.t.Helper()
	var rd strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = *strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, &rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *env) register(email, password string) map[string]any {
	e.t.Helper()
	code, out := e.do("POST", "/api/auth/register", "", map[string]any{"email": email, "password": password})
	if code != http.StatusCreated {
		e.t.Fatalf("register: %d %v", code, out)
	}
	return out
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

func TestRegisterAndMe(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("Ann@Example.com", "correct horse")
		user := out["user"].(map[string]any)
		if user["email"] != "ann@example.com" || user["role_id"] != "user" {
			t.Fatalf("user %v", user)
		}
		if _, leaked := user["password"]; leaked {
			t.Fatal("password hash in response")
		}
		code, me := e.do("GET", "/api/auth/me", str(out, "access_token"), nil)
		if code != 200 || me["email"] != "ann@example.com" || me["id"] != user["id"] {
			t.Fatalf("me %d %v", code, me)
		}
		if code, _ := e.do("GET", "/api/auth/me", "", nil); code != 401 {
			t.Fatalf("me without token: %d", code)
		}
	})
}

func TestRegisterValidation(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		for name, body := range map[string]map[string]any{
			"bad email":      {"email": "nope", "password": "correct horse"},
			"display name":   {"email": "Ann <a@x.io>", "password": "correct horse"},
			"short password": {"email": "a@x.io", "password": "short"},
			"missing":        {},
		} {
			if code, _ := e.do("POST", "/api/auth/register", "", body); code != 400 {
				t.Errorf("%s: got %d", name, code)
			}
		}
	})
}

func TestRegisterIgnoresClientRole(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		code, out := e.do("POST", "/api/auth/register", "", map[string]any{
			"email": "a@x.io", "password": "correct horse", "role": "admin", "role_id": "admin",
		})
		if code != 201 || out["user"].(map[string]any)["role_id"] != "user" {
			t.Fatalf("%d %v", code, out)
		}
	})
}

func TestRegisterDuplicateEmailIsGeneric(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		e.register("a@x.io", "correct horse")
		code, out := e.do("POST", "/api/auth/register", "", map[string]any{"email": "a@x.io", "password": "correct horse"})
		if code != 400 || out["error"] != "registration failed" {
			t.Fatalf("%d %v", code, out)
		}
	})
}

func TestLogin(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		e.register("a@x.io", "correct horse")
		code, out := e.do("POST", "/api/auth/login", "", map[string]any{"email": "A@x.io", "password": "correct horse"})
		if code != 200 || str(out, "access_token") == "" || str(out, "refresh_token") == "" {
			t.Fatalf("%d %v", code, out)
		}
	})
}

func TestLoginFailuresAreIndistinguishable(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		e.register("a@x.io", "correct horse")
		c1, wrong := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "wrong password"})
		c2, unknown := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ghost@x.io", "password": "wrong password"})
		if c1 != 401 || c2 != 401 || wrong["error"] != unknown["error"] {
			t.Fatalf("%d %v / %d %v", c1, wrong, c2, unknown)
		}
	})
}

func TestRefreshRotates(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		first := e.register("a@x.io", "correct horse")
		code, second := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": first["refresh_token"]})
		if code != 200 || second["refresh_token"] == first["refresh_token"] {
			t.Fatalf("%d %v", code, second)
		}
		if code, _ := e.do("GET", "/api/auth/me", str(second, "access_token"), nil); code != 200 {
			t.Fatalf("new access token: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": "garbage"}); code != 401 {
			t.Fatalf("garbage: %d", code)
		}
	})
}

func TestRefreshReuseRevokesSession(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		first := e.register("a@x.io", "correct horse")
		_, second := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": first["refresh_token"]})
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": first["refresh_token"]}); code != 401 {
			t.Fatalf("reuse: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": second["refresh_token"]}); code != 401 {
			t.Fatalf("descendant token survived reuse: %d", code)
		}
		if code, _ := e.do("GET", "/api/auth/me", str(second, "access_token"), nil); code != 401 {
			t.Fatalf("access token survived revocation: %d", code)
		}
	})
}

func TestExpiredAccessToken(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		e.now = e.now.Add(e.svc.AccessTTL + time.Second)
		if code, _ := e.do("GET", "/api/auth/me", str(out, "access_token"), nil); code != 401 {
			t.Fatalf("me: %d", code)
		}
		if code, _ := e.do("GET", "/whoami", str(out, "access_token"), nil); code != 401 {
			t.Fatalf("middleware: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": out["refresh_token"]}); code != 200 {
			t.Fatalf("refresh after access expiry: %d", code)
		}
	})
}

func TestExpiredRefreshToken(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		e.now = e.now.Add(e.svc.RefreshTTL + time.Second)
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": out["refresh_token"]}); code != 401 {
			t.Fatalf("got %d", code)
		}
	})
}

func TestLogoutRevokesSession(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		if code, _ := e.do("POST", "/api/auth/logout", "", map[string]any{"refresh_token": out["refresh_token"]}); code != 204 {
			t.Fatalf("logout: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": out["refresh_token"]}); code != 401 {
			t.Fatalf("refresh after logout: %d", code)
		}
		if code, _ := e.do("GET", "/api/auth/me", str(out, "access_token"), nil); code != 401 {
			t.Fatalf("me after logout: %d", code)
		}
	})
}

func TestMiddlewareResolvesUser(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		out := e.register("a@x.io", "correct horse")
		req := httptest.NewRequest("GET", "/whoami", nil)
		rec := httptest.NewRecorder()
		e.srv.ServeHTTP(rec, req)
		if rec.Body.String() != "anonymous" {
			t.Fatalf("got %q", rec.Body)
		}
		req = httptest.NewRequest("GET", "/whoami", nil)
		req.Header.Set("Authorization", "Bearer "+str(out, "access_token"))
		rec = httptest.NewRecorder()
		e.srv.ServeHTTP(rec, req)
		if rec.Body.String() != "a@x.io|user" {
			t.Fatalf("got %q", rec.Body)
		}
		if code, _ := e.do("GET", "/whoami", "forged.token.value", nil); code != 401 {
			t.Fatalf("forged: %d", code)
		}
	})
}

func TestRegisterAcceptsCustomUserFields(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		setup(t, s, schema.Fields{"name": schema.String()})
		addRole(t, s, "user")
		users, _ := Users(schema.Fields{"name": schema.String()})
		svc, _ := NewService(s, users, "user", strings.Repeat("k", 32))
		svc.Init(ctx)
		mux := http.NewServeMux()
		svc.Routes(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/auth/register",
			strings.NewReader(`{"email":"a@x.io","password":"correct horse","name":"Ann"}`)))
		if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"name":"Ann"`) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
}

func TestPluginAPI(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		u, err := e.svc.CreateUser(ctx, map[string]any{"email": " Ann@X.io "})
		if err != nil {
			t.Fatal(err)
		}
		if u.Email != "ann@x.io" || u.Role != "user" || u.Verified {
			t.Fatalf("created %+v", u)
		}
		for _, bad := range []map[string]any{
			{"email": "a@x.io", "role_id": "admin"},
			{"email": "a@x.io", "password": "secret-pass"},
			{"email": "a@x.io", "verified": true},
			{"email": "a@x.io", "nope": 1},
			{"email": "bad"},
		} {
			if _, err := e.svc.CreateUser(ctx, bad); err == nil {
				t.Fatalf("accepted %v", bad)
			}
		}
		if _, err := e.svc.CreateUser(ctx, map[string]any{"email": "ann@x.io"}); err == nil {
			t.Fatal("duplicate email accepted")
		}

		found, err := e.svc.FindUser(ctx, "email", "ANN@x.io")
		if err != nil || found.ID != u.ID {
			t.Fatalf("find by email: %v %v", found, err)
		}
		if f, err := e.svc.FindUser(ctx, "id", u.ID); err != nil || f.Email != "ann@x.io" {
			t.Fatalf("find by id: %v %v", f, err)
		}
		if _, err := e.svc.FindUser(ctx, "email", "none@x.io"); err != ErrUserNotFound {
			t.Fatalf("missing: %v", err)
		}
		if _, err := e.svc.FindUser(ctx, "password", "x"); err == nil {
			t.Fatal("lookup by password allowed")
		}

		if err := e.svc.MarkVerified(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
		if f, _ := e.svc.FindUser(ctx, "id", u.ID); !f.Verified {
			t.Fatal("not verified")
		}
		if err := e.svc.MarkVerified(ctx, "missing"); err != ErrUserNotFound {
			t.Fatalf("verify missing: %v", err)
		}

		if _, err := e.svc.IssueSession(ctx, "missing"); err != ErrUserNotFound {
			t.Fatalf("session for missing user: %v", err)
		}
		tok, err := e.svc.IssueSession(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		if code, _ := e.do("GET", "/whoami", tok.Access, nil); code != 200 {
			t.Fatalf("whoami %d", code)
		}
		code, body := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": tok.Refresh})
		if code != 200 {
			t.Fatalf("refresh: %d", code)
		}
		next := body["refresh_token"].(string)
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": tok.Refresh}); code != 401 {
			t.Fatalf("reuse: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": next}); code != 401 {
			t.Fatalf("session survived reuse: %d", code)
		}
	})
}

func TestPluginAPIUndeclaredDefaultRole(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		e.svc.Default = "ghost"
		if _, err := e.svc.CreateUser(ctx, map[string]any{"email": "a@x.io"}); err == nil {
			t.Fatal("user created with an undeclared role")
		}
	})
}
