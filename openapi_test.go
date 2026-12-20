package orbit

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func specApp(t *testing.T, env string, setup func(*App)) *httpResult {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	setup(app)
	h := serve(t, app)
	rec := call(h, "GET", "/api/openapi.json", "")
	return &httpResult{code: rec.Code, body: rec.Body.Bytes()}
}

type httpResult struct {
	code int
	body []byte
}

func (r *httpResult) paths(t *testing.T) map[string]map[string]any {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]any
	}
	if err := json.Unmarshal(r.body, &doc); err != nil {
		t.Fatalf("%v: %s", err, r.body)
	}
	return doc.Paths
}

func TestOpenAPIListsCollectionsRoutesAndDocumentedHandlers(t *testing.T) {
	type in struct {
		ID string `path:"id"`
	}
	type out struct {
		OK bool `json:"ok"`
	}
	res := specApp(t, "development", func(app *App) {
		app.Collection("posts", Fields{"title": String().Required()})
		Route(app, "POST /api/posts/{id}/publish", func(*Ctx, in) (out, error) { return out{}, nil }, Summary("Publish"), RequireAuth())
		app.HandleFunc("GET /hidden", func(http.ResponseWriter, *http.Request) {})
		app.HandleFunc("GET /shown", func(http.ResponseWriter, *http.Request) {}, Doc{
			Summary:   "Shown",
			Responses: map[int]DocBody{200: {ContentType: "application/json", Example: out{OK: true}}},
		})
	})
	if res.code != 200 {
		t.Fatalf("status %d", res.code)
	}
	paths := res.paths(t)
	for _, p := range []string{"/api/collections/posts/records", "/api/auth/login", "/api/posts/{id}/publish", "/shown"} {
		if paths[p] == nil {
			t.Errorf("%s missing", p)
		}
	}
	if paths["/hidden"] != nil || paths["/health"] != nil {
		t.Error("an undocumented route is listed")
	}
	if paths["/api/posts/{id}/publish"]["post"].(map[string]any)["summary"] != "Publish" {
		t.Error("typed route summary lost")
	}
}

func TestSwaggerUIPage(t *testing.T) {
	for _, c := range []struct {
		env   string
		setup func(*App)
		want  int
	}{
		{"development", func(*App) {}, 200},
		{"production", func(*App) {}, 404},
		{"production", func(a *App) { a.OpenAPI(true) }, 200},
		{"development", func(a *App) { a.OpenAPI(false) }, 404},
	} {
		app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, Env: c.env})
		if err != nil {
			t.Fatal(err)
		}
		app.Roles(Role("user"))
		app.DefaultRole(Role("user"))
		c.setup(app)
		rec := call(serve(t, app), "GET", "/api/docs", "")
		if rec.Code != c.want {
			t.Errorf("ENV=%s: status %d, want %d", c.env, rec.Code, c.want)
			continue
		}
		if c.want != 200 {
			continue
		}
		body := rec.Body.String()
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") ||
			!strings.Contains(body, "swagger-ui") || !strings.Contains(body, "/api/openapi.json") {
			t.Errorf("ENV=%s: not a Swagger UI page: %s", c.env, body)
		}
	}
}

func TestOpenAPIDefaultsFollowEnv(t *testing.T) {
	none := func(*App) {}
	for _, c := range []struct {
		env   string
		setup func(*App)
		want  int
	}{
		{"development", none, 200},
		{"production", none, 404},
		{"production", func(a *App) { a.OpenAPI(true) }, 200},
		{"development", func(a *App) { a.OpenAPI(false) }, 404},
	} {
		if got := specApp(t, c.env, c.setup).code; got != c.want {
			t.Errorf("ENV=%s: status %d, want %d", c.env, got, c.want)
		}
	}
}

func TestOpenAPIDescribesUploadAndDownloadRoutes(t *testing.T) {
	type up struct {
		File  Upload `form:"file"`
		Label string `form:"label"`
	}
	res := specApp(t, "development", func(app *App) {
		Route(app, "POST /import", func(*Ctx, up) (struct{}, error) { return struct{}{}, nil })
		Route(app, "GET /export", func(*Ctx, struct{}) (Download, error) { return Download{}, nil })
	})
	paths := res.paths(t)
	form := paths["/import"]["post"].(map[string]any)["requestBody"].(map[string]any)["content"].(map[string]any)["multipart/form-data"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)
	if form["file"].(map[string]any)["format"] != "binary" || form["label"].(map[string]any)["type"] != "string" {
		t.Errorf("upload form %v", form)
	}
	ok := paths["/export"]["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/octet-stream"].(map[string]any)["schema"].(map[string]any)
	if ok["format"] != "binary" {
		t.Errorf("download %v", ok)
	}
}
