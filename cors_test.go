package orbit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func corsApp(t *testing.T, cfg config) *App {
	t.Helper()
	cfg.JWTSecret, cfg.DBURL = testSecret, "sqlite::memory:"
	app, err := newApp(cfg)
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	return app
}

func serveCORS(t *testing.T, app *App, method, path, origin string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	return rec
}

func TestCORSDisabledSendsNoHeaders(t *testing.T) {
	app := corsApp(t, config{})
	rec := serveCORS(t, app, "OPTIONS", "/health", "https://a.example", map[string]string{"Access-Control-Request-Method": "GET"})
	for k := range rec.Header() {
		if strings.HasPrefix(k, "Access-Control-") || k == "Vary" {
			t.Errorf("header %s sent", k)
		}
	}
}

func TestCORSListedAndUnlistedOrigin(t *testing.T) {
	app := corsApp(t, config{CORSOrigins: []string{"https://a.example"}})
	rec := serveCORS(t, app, "GET", "/health", "https://a.example", nil)
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://a.example" || rec.Header().Get("Vary") != "Origin" {
		t.Fatalf("listed: %v", rec.Header())
	}
	rec = serveCORS(t, app, "GET", "/health", "https://evil.example", nil)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "" || rec.Header().Get("Vary") != "Origin" {
		t.Fatalf("unlisted: %d %v", rec.Code, rec.Header())
	}
	rec = serveCORS(t, app, "GET", "/health", "", nil)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("no origin: %v", rec.Header())
	}
}

func TestCORSWildcard(t *testing.T) {
	app := corsApp(t, config{CORSOrigins: []string{"*"}})
	rec := serveCORS(t, app, "GET", "/health", "https://any.example", nil)
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Vary") != "Origin" {
		t.Fatalf("%v", rec.Header())
	}
}

func TestCORSPreflightBeforeAuthAndRateLimit(t *testing.T) {
	app := corsApp(t, config{CORSOrigins: []string{"https://a.example"}})
	app.RateLimit(RateLimitAuth, 1, time.Minute)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	h := app.Handler()
	for range 3 {
		req := httptest.NewRequest("OPTIONS", "/api/auth/login", nil)
		req.Header.Set("Origin", "https://a.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		hd := rec.Header()
		if rec.Code != http.StatusNoContent || hd.Get("Access-Control-Allow-Headers") != "authorization, content-type" ||
			hd.Get("Access-Control-Allow-Origin") != "https://a.example" || hd.Get("Access-Control-Allow-Methods") == "" ||
			hd.Get("Access-Control-Max-Age") == "" || !strings.Contains(strings.Join(hd.Values("Vary"), ","), "Origin") {
			t.Fatalf("preflight %d %v", rec.Code, hd)
		}
	}
}

func TestCORSCredentials(t *testing.T) {
	app := corsApp(t, config{})
	app.CORS(CORSConfig{Origins: []string{"*"}, Credentials: true})
	if _, err := app.Start(context.Background()); err == nil {
		t.Fatal("credentials with * started")
	}

	app = corsApp(t, config{})
	app.CORS(CORSConfig{Origins: []string{"https://a.example"}, Credentials: true})
	rec := serveCORS(t, app, "GET", "/health", "https://a.example", nil)
	if rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("%v", rec.Header())
	}
}

func TestCORSCodeWinsOverEnvironment(t *testing.T) {
	app := corsApp(t, config{CORSOrigins: []string{"https://env.example"}})
	app.CORS(CORSConfig{Origins: []string{"https://code.example"}})
	if serveCORS(t, app, "GET", "/health", "https://env.example", nil).Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("environment origin allowed")
	}
	if serveCORS(t, app, "GET", "/health", "https://code.example", nil).Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("code origin refused")
	}
}

func TestCORSHeadersOnStreamAndFile(t *testing.T) {
	app := corsApp(t, config{CORSOrigins: []string{"https://a.example"}})
	app.Collection("docs", Fields{"scan": File()})
	app.ReadRule("docs", func(*Ctx) Filter { return Allow() })
	app.CreateRule("docs", func(*Ctx) bool { return true })
	app.Storage(&memStorage{files: map[string]string{}})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	req := multipartRequest(t, "POST", srv.URL+"/api/collections/docs/records", nil, "scan", "a.txt", "hello")
	req.RequestURI = ""
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	json.NewDecoder(resp.Body).Decode(&rec)
	resp.Body.Close()
	id, _ := rec["id"].(string)
	if resp.StatusCode != 200 && resp.StatusCode != 201 || id == "" {
		t.Fatalf("create %d %v", resp.StatusCode, rec)
	}

	get := func(path string) *http.Response {
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		r.Header.Set("Origin", "https://a.example")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	file := get("/api/files/docs/" + id + "/scan")
	file.Body.Close()
	if file.StatusCode != 200 || file.Header.Get("Access-Control-Allow-Origin") != "https://a.example" {
		t.Fatalf("file %d %v", file.StatusCode, file.Header)
	}
	sse := get("/api/realtime?collections=docs")
	defer sse.Body.Close()
	if sse.StatusCode != 200 || sse.Header.Get("Content-Type") != "text/event-stream" || sse.Header.Get("Access-Control-Allow-Origin") != "https://a.example" {
		t.Fatalf("sse %d %v", sse.StatusCode, sse.Header)
	}
}
