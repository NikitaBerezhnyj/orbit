package orbit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomRouteReadsUserAndQueriesCollection(t *testing.T) {
	app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	app.Collection("posts", Fields{"title": String()})
	app.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
		c := CtxFrom(r)
		if c.User == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		n, err := c.DB.Count(r.Context(), "posts", Eq("title", "a"))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		var total int
		if err := c.DB.Raw().QueryRowContext(r.Context(), "SELECT COUNT(*) FROM posts").Scan(&total); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"user": c.User.ID, "matching": n, "total": total})
	})
	if err := app.openStore(); err != nil {
		t.Fatal(err)
	}
	defer app.store.Close()
	if _, err := app.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := app.startAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"a", "b", "a"} {
		if err := app.store.Insert(context.Background(), "posts", Record{"id": title + string(rune(i+65)), "title": title, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	h := app.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/stats", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"email":"a@example.com","password":"correct horse battery"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	var reg struct {
		Token string `json:"access_token"`
		User  struct{ ID string }
	}
	json.Unmarshal(rec.Body.Bytes(), &reg)
	if reg.Token == "" {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/stats", nil)
	req.Header.Set("Authorization", "Bearer "+reg.Token)
	h.ServeHTTP(rec, req)
	var out struct {
		User            string
		Matching, Total int
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || out.User == "" || out.Matching != 2 || out.Total != 3 {
		t.Fatalf("authed: %d %s", rec.Code, rec.Body)
	}
}
