package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit"
)

func specPaths(t *testing.T, h interface {
	ServeHTTP(http.ResponseWriter, *http.Request)
}) map[string]map[string]any {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/openapi.json", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return doc.Paths
}

func TestOpenAPIDescribesOAuthOnlyWithThePlugin(t *testing.T) {
	e := setup(t, "sqlite::memory:", "http://localhost:8090", func(a *orbit.App) { a.OpenAPI(true) })
	paths := specPaths(t, e.h)
	for path, methods := range map[string][]string{
		"/api/auth/oauth/{provider}":            {"get"},
		"/api/auth/oauth/{provider}/callback":   {"get", "post"},
		"/api/auth/oauth/exchange":              {"post"},
		"/api/auth/oauth/identities":            {"get"},
		"/api/auth/oauth/identities/{provider}": {"delete"},
	} {
		for _, m := range methods {
			if paths[path][m] == nil {
				t.Errorf("%s %s missing from the specification", m, path)
			}
		}
	}
	start, _ := json.Marshal(paths["/api/auth/oauth/{provider}"]["get"])
	for _, want := range []string{`"302"`, `"Location"`, `"Set-Cookie"`, `"challenge"`, `"redirect"`, `"link"`} {
		if !strings.Contains(string(start), want) {
			t.Errorf("start operation lacks %s: %s", want, start)
		}
	}
	ids, _ := json.Marshal(paths["/api/auth/oauth/identities"]["get"])
	if !strings.Contains(string(ids), `"security"`) {
		t.Errorf("identities should need the bearer token: %s", ids)
	}
	exch, _ := json.Marshal(paths["/api/auth/oauth/exchange"]["post"])
	if !strings.Contains(string(exch), `"verifier"`) {
		t.Errorf("exchange request body not described: %s", exch)
	}
}

func TestOpenAPIOmitsOAuthWithoutThePlugin(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("DB_URL", "sqlite::memory:")
	app, err := orbit.New()
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	app.OpenAPI(true)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	for path := range specPaths(t, app.Handler()) {
		if strings.Contains(path, "/oauth/") {
			t.Errorf("%s listed without the plugin", path)
		}
	}
}
