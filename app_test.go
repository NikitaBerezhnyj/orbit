package orbit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestHealth(t *testing.T) {
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, Env: "development"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Fatalf("body %s", got)
	}
}

func TestHandle(t *testing.T) {
	app, _ := newApp(config{JWTSecret: testSecret})
	app.HandleFunc("GET /x", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestJWTSecretValidation(t *testing.T) {
	for _, secret := range []string{"", "short"} {
		if _, err := newApp(config{JWTSecret: secret}); err == nil {
			t.Fatalf("secret %q accepted", secret)
		}
	}
}

func TestCollectionPanicsOnInvalidDeclaration(t *testing.T) {
	a, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: strings.Repeat("s", 32)})
	if err != nil {
		t.Fatal(err)
	}
	a.Collection("posts", Fields{"title": String().Required(), "author_id": Relation("authors")})
	for name, fn := range map[string]func(){
		"relation cycle":  func() { a.Collection("authors", Fields{"post_id": Relation("posts")}) },
		"set null needed": func() { a.Collection("tags", Fields{"post_id": Relation("posts").Required().OnDelete(SetNull)}) },
		"duplicate": func() { a.Collection("posts", Fields{}) },
		"bad name":  func() { a.Collection("Bad", Fields{}) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			fn()
		}()
	}
}

func TestServeRefusesPendingDestructiveMigration(t *testing.T) {
	path := t.TempDir() + "/orbit.db"
	app, _ := newApp(config{Port: "0", DBURL: "sqlite:" + path, JWTSecret: testSecret})
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	app.Collection("posts", Fields{"title": String(), "body": String()})
	if err := app.migrate(nil, nil, io.Discard); err != nil {
		t.Fatal(err)
	}

	app, _ = newApp(config{Port: "0", DBURL: "sqlite:" + path, JWTSecret: testSecret})
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	app.Collection("posts", Fields{"title": String()})
	err := app.serve()
	if err == nil || !strings.Contains(err.Error(), "orbit migrate") {
		t.Fatalf("serve err: %v", err)
	}
	err = app.migrate(nil, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--allow-destructive") {
		t.Fatalf("migrate without terminal: %v", err)
	}
	if err := app.migrate([]string{"--allow-destructive"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestStartupRoleErrors(t *testing.T) {
	app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	if err := app.openStore(); err != nil {
		t.Fatal(err)
	}
	defer app.store.Close()
	if _, err := app.sync(context.Background()); err == nil {
		t.Fatal("missing default role must fail")
	}
	app.Roles(Role("admin"))
	app.DefaultRole(Role("user"))
	if _, err := app.sync(context.Background()); err == nil {
		t.Fatal("undeclared default role must fail")
	}
	app.Roles(Role("user"))
	if _, err := app.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestServeRejectsRulesForUnknownCollection(t *testing.T) {
	app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	app.Collection("posts", Fields{"title": String()})
	app.ReadRule("posts", func(*Ctx) Filter { return Allow() })
	if err := app.validateRules(); err != nil {
		t.Fatal(err)
	}
	app.CreateRule("ghosts", func(*Ctx) bool { return true })
	if err := app.serve(); err == nil || !strings.Contains(err.Error(), `"ghosts"`) {
		t.Fatalf("serve: %v", err)
	}
}

func TestRateLimitOnAuthRoutes(t *testing.T) {
	handlers := map[*App]http.Handler{}
	status := func(app *App, path string) int {
		if handlers[app] == nil {
			handlers[app] = app.Handler()
		}
		w := httptest.NewRecorder()
		handlers[app].ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		return w.Code
	}
	newTestApp := func() *App {
		app, _ := newApp(config{Port: "0", JWTSecret: testSecret})
		app.HandleFunc("POST /api/auth/ping", func(http.ResponseWriter, *http.Request) {})
		app.HandleFunc("POST /api/other", func(http.ResponseWriter, *http.Request) {})
		return app
	}

	app := newTestApp()
	app.RateLimit(RateLimitAuth, 2, time.Hour)
	//lint:ignore SA4000 each call consumes one request of the rate limit
	if status(app, "/api/auth/ping") != 200 || status(app, "/api/auth/ping") != 200 || status(app, "/api/auth/ping") != 429 {
		t.Fatal("third auth request should be limited")
	}
	if status(app, "/api/other") != 200 {
		t.Fatal("non-auth routes are not limited")
	}

	off := newTestApp()
	off.RateLimit(RateLimitAuth, 0, time.Minute)
	for i := 0; i < 20; i++ {
		if status(off, "/api/auth/ping") != 200 {
			t.Fatal("n <= 0 must disable the limit")
		}
	}

	def := newTestApp()
	for i := 0; i < 10; i++ {
		status(def, "/api/auth/ping")
	}
	if status(def, "/api/auth/ping") != 429 {
		t.Fatal("default is 10 per minute")
	}
}

func TestRateLimitGroupDeclarations(t *testing.T) {
	app, _ := newApp(config{Port: "0", JWTSecret: testSecret})
	for name, f := range map[string]func(){
		"custom group without patterns": func() { app.RateLimit("uploads", 5, time.Minute) },
		"auth group with patterns":      func() { app.RateLimit(RateLimitAuth, 5, time.Minute, "/x") },
		"invalid pattern":               func() { app.RateLimit("x", 5, time.Minute, "bad pattern {") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s must panic", name)
				}
			}()
			f()
		}()
	}
}

func TestRateLimitCustomGroup(t *testing.T) {
	app, _ := newApp(config{Port: "0", JWTSecret: testSecret})
	app.HandleFunc("POST /api/up", func(http.ResponseWriter, *http.Request) {})
	app.RateLimit("uploads", 1, time.Hour, "POST /api/up")
	h := app.Handler()
	do := func() int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/up", nil))
		return w.Code
	}
	if do() != 200 || do() != 429 {
		t.Fatal("custom group must limit its pattern")
	}
}

func TestReady(t *testing.T) {
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, Env: "development"})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	get := func() (int, string) {
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/ready", nil))
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	if code, body := get(); code != http.StatusOK || body != `{"status":"ok"}` {
		t.Fatalf("working store: %d %s", code, body)
	}
	stop()
	if code, body := get(); code != http.StatusServiceUnavailable || body != `{"status":"unavailable"}` {
		t.Fatalf("closed store: %d %s", code, body)
	}
}
