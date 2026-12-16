package orbit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func routeApp(t *testing.T) *App {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	return app
}

func serve(t *testing.T, app *App) http.Handler {
	t.Helper()
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	return app.Handler()
}

func call(h http.Handler, method, target, body string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRouteFillsInputFromEverySource(t *testing.T) {
	type in struct {
		ID      string  `path:"id"`
		Name    string  `json:"name"`
		Count   int     `json:"count"`
		Page    int     `query:"page"`
		Ratio   float64 `query:"ratio"`
		Flag    bool    `query:"flag"`
		Opt     *int    `query:"opt"`
		Agent   string  `header:"X-Agent"`
		Ignored string
	}
	app := routeApp(t)
	Route(app, "POST /api/things/{id}", func(c *Ctx, in in) (in, error) { return in, nil })
	h := serve(t, app)

	rec := call(h, "POST", "/api/things/abc?page=3&ratio=1.5&flag=true&opt=9&Ignored=q", `{"name":"n","count":2,"Ignored":"j"}`, "X-Agent", "ua")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		ID, Name, Agent, Ignored string
		Count, Page              int
		Ratio                    float64
		Flag                     bool
		Opt                      *int
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out.ID != "abc" || out.Name != "n" || out.Count != 2 || out.Page != 3 || out.Ratio != 1.5 || !out.Flag ||
		out.Opt == nil || *out.Opt != 9 || out.Agent != "ua" || out.Ignored != "" {
		t.Fatalf("%+v", out)
	}

	rec = call(h, "POST", "/api/things/x", "")
	if rec.Code != 200 {
		t.Fatalf("empty body: %d %s", rec.Code, rec.Body)
	}
}

func TestRouteRejectsWrongInput(t *testing.T) {
	type in struct {
		ID    int    `path:"id"`
		Page  int    `query:"page"`
		Limit uint8  `header:"X-Limit"`
		Name  string `json:"name"`
	}
	app := routeApp(t)
	Route(app, "POST /api/n/{id}", func(c *Ctx, in in) (string, error) { return "ok", nil })
	h := serve(t, app)

	for name, rec := range map[string]*httptest.ResponseRecorder{
		"path type":      call(h, "POST", "/api/n/x", `{}`),
		"query type":     call(h, "POST", "/api/n/1?page=abc", `{}`),
		"header range":   call(h, "POST", "/api/n/1", `{}`, "X-Limit", "300"),
		"body type":      call(h, "POST", "/api/n/1", `{"name":5}`),
		"malformed body": call(h, "POST", "/api/n/1", `{"name":`),
		"body not obj":   call(h, "POST", "/api/n/1", `[1]`),
	} {
		if rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := call(h, "POST", "/api/n/1?page=2", `{"name":"a"}`, "X-Limit", "200"); rec.Code != 200 {
		t.Errorf("valid: %d %s", rec.Code, rec.Body)
	}
}

func TestRouteMapsErrors(t *testing.T) {
	app := routeApp(t)
	fail := func(err error) func(*Ctx, struct{}) (struct{}, error) {
		return func(*Ctx, struct{}) (struct{}, error) { return struct{}{}, err }
	}
	Route(app, "GET /e/notfound", fail(ErrNotFound))
	Route(app, "GET /e/wrapped", fail(fmt.Errorf("post 3: %w", ErrNotFound)))
	Route(app, "GET /e/forbidden", fail(ErrForbidden))
	Route(app, "GET /e/unauthorized", fail(ErrUnauthorized))
	Route(app, "GET /e/invalid", fail(ValidationError{"title": "is required"}))
	Route(app, "GET /e/other", fail(errors.New("secret database detail")))
	h := serve(t, app)

	for path, want := range map[string]int{"notfound": 404, "wrapped": 404, "forbidden": 403, "unauthorized": 401, "invalid": 400, "other": 500} {
		rec := call(h, "GET", "/e/"+path, "")
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
		if strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s leaked: %s", path, rec.Body)
		}
	}
	if body := call(h, "GET", "/e/invalid", "").Body.String(); !strings.Contains(body, "title is required") {
		t.Errorf("validation body: %s", body)
	}
}

func TestRouteRequireAuth(t *testing.T) {
	app := routeApp(t)
	Route(app, "GET /api/whoami", func(c *Ctx, _ struct{}) (map[string]string, error) {
		return map[string]string{"id": c.User.ID}, nil
	}, RequireAuth())
	h := serve(t, app)

	if rec := call(h, "GET", "/api/whoami", ""); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	rec := call(h, "POST", "/api/auth/register", `{"email":"a@example.com","password":"correct horse battery"}`, "Content-Type", "application/json")
	var reg struct {
		AccessToken string `json:"access_token"`
	}
	json.Unmarshal(rec.Body.Bytes(), &reg)
	if reg.AccessToken == "" {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	rec = call(h, "GET", "/api/whoami", "", "Authorization", "Bearer "+reg.AccessToken)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"`) {
		t.Fatalf("signed in: %d %s", rec.Code, rec.Body)
	}
}

func TestRouteRawKeepsBytesForSignature(t *testing.T) {
	type payload struct {
		Event string `json:"event"`
	}
	type in struct {
		Body Raw[payload]
		Sig  string `header:"X-Signature"`
	}
	app := routeApp(t)
	Route(app, "POST /hooks/in", func(c *Ctx, in in) (string, error) {
		mac := hmac.New(sha256.New, []byte("secret"))
		mac.Write(in.Body.Bytes)
		if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(in.Sig)) {
			return "", ErrUnauthorized
		}
		return in.Body.Value.Event, nil
	})
	h := serve(t, app)

	body := `{ "event" : "push" }`
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte(body))
	sig := hex.EncodeToString(mac.Sum(nil))

	if rec := call(h, "POST", "/hooks/in", body, "X-Signature", sig); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `"push"` {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	if rec := call(h, "POST", "/hooks/in", `{"event":"push"}`, "X-Signature", sig); rec.Code != 401 {
		t.Fatalf("re-serialised body must fail the signature: %d", rec.Code)
	}
	if rec := call(h, "POST", "/hooks/in", `nope`, "X-Signature", sig); rec.Code != 400 {
		t.Fatalf("malformed: %d", rec.Code)
	}
}

func TestRouteRedirect(t *testing.T) {
	app := routeApp(t)
	Route(app, "GET /go/{slug}", func(c *Ctx, in struct {
		Slug string `path:"slug"`
	}) (struct{}, error) {
		return struct{}{}, Redirect("/to/" + in.Slug)
	})
	h := serve(t, app)
	rec := call(h, "GET", "/go/x", "")
	if rec.Code != 302 || rec.Header().Get("Location") != "/to/x" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
}

func TestRouteRecordsMetadata(t *testing.T) {
	type in struct {
		ID string `path:"id"`
	}
	type out struct{ OK bool }
	app := routeApp(t)
	Route(app, "POST /api/p/{id}/publish", func(*Ctx, in) (out, error) { return out{}, nil }, Summary("Publish"), RequireAuth())
	Route(app, "/any", func(*Ctx, struct{}) (struct{}, error) { return struct{}{}, nil })
	if len(app.routes) != 2 {
		t.Fatalf("%+v", app.routes)
	}
	r := app.routes[0]
	if r.Method != "POST" || r.Path != "/api/p/{id}/publish" || r.Summary != "Publish" || !r.Auth ||
		len(r.Params) != 1 || r.Params[0].In != "path" || r.Responses[200].Type.Name() != "out" {
		t.Fatalf("%+v", r)
	}
	if r := app.routes[1]; r.Method != "" || r.Path != "/any" || r.Auth || r.Summary != "" {
		t.Fatalf("%+v", r)
	}
}

func TestRouteRegistrationErrorsFailStart(t *testing.T) {
	type noPath struct{}
	type extraPath struct {
		ID string `path:"id"`
	}
	type badTag struct {
		Tags []string `query:"tags"`
	}
	noop := func(*Ctx, struct{}) (struct{}, error) { return struct{}{}, nil }
	for name, register := range map[string]func(*App){
		"missing path field": func(a *App) {
			Route(a, "GET /x/{id}", func(*Ctx, noPath) (struct{}, error) { return struct{}{}, nil })
		},
		"path field without parameter": func(a *App) {
			Route(a, "GET /x", func(*Ctx, extraPath) (struct{}, error) { return struct{}{}, nil })
		},
		"duplicate pattern": func(a *App) {
			Route(a, "GET /x", noop)
			Route(a, "GET /x", noop)
		},
		"conflicts with Handle": func(a *App) {
			a.HandleFunc("GET /x", func(http.ResponseWriter, *http.Request) {})
			Route(a, "GET /x", noop)
		},
		"unsupported tag type": func(a *App) {
			Route(a, "GET /x", func(*Ctx, badTag) (struct{}, error) { return struct{}{}, nil })
		},
		"input not a struct": func(a *App) {
			Route(a, "GET /x", func(*Ctx, string) (struct{}, error) { return struct{}{}, nil })
		},
	} {
		app := routeApp(t)
		register(app)
		stop, err := app.Start(context.Background())
		if err == nil {
			stop()
			t.Errorf("%s: Start succeeded", name)
			continue
		}
		if !strings.Contains(err.Error(), "route") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
