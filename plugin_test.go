package orbit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pluginFunc struct {
	install func(*App) error
}

func (p *pluginFunc) Install(a *App) error { return p.install(a) }

type otherPlugin struct{ pluginFunc }

func pluginApp(t *testing.T) *App {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	return app
}

func TestPluginsInstallInOrder(t *testing.T) {
	app := pluginApp(t)
	var order []string
	record := func(n string) func(*App) error {
		return func(*App) error { order = append(order, n); return nil }
	}
	app.Use(&pluginFunc{install: record("a")})
	app.Use(&otherPlugin{pluginFunc{install: record("b")}})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if strings.Join(order, ",") != "a,b" {
		t.Fatalf("order %v", order)
	}
}

func TestPluginRegistersCollectionHookAndRoute(t *testing.T) {
	app := pluginApp(t)
	app.Use(&pluginFunc{install: func(a *App) error {
		a.Collection("notes", Fields{"title": String()})
		a.CreateRule("notes", func(*Ctx) bool { return true })
		a.BeforeCreate("notes", func(_ *Ctx, r *Record) error {
			r.Set("title", "from hook")
			return nil
		})
		a.HandleFunc("GET /plugin", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("hi")) })
		return nil
	}})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	h := app.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/plugin", nil))
	if rec.Body.String() != "hi" {
		t.Fatalf("route: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/collections/notes/records", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "from hook") {
		t.Fatalf("hook did not run: %s", rec.Body)
	}
}

func TestPluginErrorStopsStartup(t *testing.T) {
	app := pluginApp(t)
	boom := errors.New("boom")
	app.Use(&pluginFunc{install: func(*App) error { return boom }})
	_, err := app.Start(context.Background())
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "pluginFunc") {
		t.Fatalf("err %v", err)
	}
}

func TestPluginInstalledTwice(t *testing.T) {
	app := pluginApp(t)
	ok := func(*App) error { return nil }
	app.Use(&pluginFunc{install: ok})
	app.Use(&pluginFunc{install: ok})
	_, err := app.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err %v", err)
	}
}

func TestUseAfterStartPanics(t *testing.T) {
	app := pluginApp(t)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	defer func() {
		if recover() == nil {
			t.Fatal("Use after Start did not panic")
		}
	}()
	app.Use(&pluginFunc{install: func(*App) error { return nil }})
}

func TestAuthBeforeStartReturnsError(t *testing.T) {
	app := pluginApp(t)
	if _, err := app.Auth().FindUser(context.Background(), "id", "x"); err == nil {
		t.Fatal("FindUser before Start returned no error")
	}
	app.Use(&pluginFunc{install: func(a *App) error {
		if _, err := a.Auth().FindUser(context.Background(), "id", "x"); err == nil {
			t.Fatal("FindUser inside Install returned no error")
		}
		return nil
	}})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	stop()
}
