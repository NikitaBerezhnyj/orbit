package blog

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type client struct {
	t *testing.T
	h http.Handler
}

func (c client) do(token, method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (c client) register(email string) (token, id string) {
	c.t.Helper()
	code, out := c.do("", "POST", "/api/auth/register", map[string]any{"email": email, "password": "correct horse battery"})
	if code != http.StatusCreated && code != http.StatusOK {
		c.t.Fatalf("register %s: %d %v", email, code, out)
	}
	code, out = c.do("", "POST", "/api/auth/login", map[string]any{"email": email, "password": "correct horse battery"})
	if code != http.StatusOK {
		c.t.Fatalf("login %s: %d %v", email, code, out)
	}
	token, _ = out["access_token"].(string)
	code, out = c.do(token, "GET", "/api/auth/me", nil)
	if code != http.StatusOK {
		c.t.Fatalf("me: %d %v", code, out)
	}
	if u, ok := out["user"].(map[string]any); ok {
		out = u
	}
	id, _ = out["id"].(string)
	if token == "" || id == "" {
		c.t.Fatalf("missing token or id: %v", out)
	}
	return token, id
}

func TestBlogRules(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", dbURL)
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		app.HandleFunc("POST /test/promote", func(w http.ResponseWriter, r *http.Request) {
			c := orbit.CtxFrom(r)
			err := c.DB.Exec(r.Context(), "UPDATE users SET role_id = 'admin' WHERE id = ?", c.User.ID)
			if err != nil {
				http.Error(w, err.Error(), 500)
			}
		})
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		c := client{t, app.Handler()}

		alice, aliceID := c.register("alice@example.com")
		bob, _ := c.register("bob@example.com")
		root, _ := c.register("root@example.com")
		if code, _ := c.do(root, "POST", "/test/promote", nil); code != http.StatusOK {
			t.Fatalf("promote: %d", code)
		}
		// the role is read per request, so the same token now acts as admin
		code, out := c.do(alice, "POST", "/api/collections/posts/records", map[string]any{"title": "Hello", "owner_id": "forged"})
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create: %d %v", code, out)
		}
		post := "/api/collections/posts/records/" + out["id"].(string)
		if out["owner_id"] != aliceID {
			t.Fatalf("owner_id = %v, want %s", out["owner_id"], aliceID)
		}

		if code, _ := c.do("", "POST", "/api/collections/posts/records", map[string]any{"title": "x"}); code != http.StatusUnauthorized && code != http.StatusForbidden {
			t.Errorf("anonymous create: %d", code)
		}
		if code, _ := c.do("", "GET", post, nil); code != http.StatusOK {
			t.Errorf("anonymous read: %d", code)
		}
		if code, _ := c.do("", "PATCH", post, map[string]any{"title": "anon"}); code != http.StatusUnauthorized && code != http.StatusForbidden {
			t.Errorf("anonymous update: %d", code)
		}
		if code, _ := c.do(bob, "PATCH", post, map[string]any{"title": "bob"}); code != http.StatusNotFound {
			t.Errorf("non-owner update: %d", code)
		}
		if code, _ := c.do(bob, "DELETE", post, nil); code != http.StatusNotFound {
			t.Errorf("non-owner delete: %d", code)
		}
		if code, out := c.do(alice, "PATCH", post, map[string]any{"title": "Mine"}); code != http.StatusOK || out["title"] != "Mine" {
			t.Errorf("owner update: %d %v", code, out)
		}
		if code, out := c.do(root, "PATCH", post, map[string]any{"title": "Admin"}); code != http.StatusOK || out["title"] != "Admin" {
			t.Errorf("admin update: %d %v", code, out)
		}
		if code, _ := c.do(root, "DELETE", post, nil); code != http.StatusNoContent && code != http.StatusOK {
			t.Errorf("admin delete: %d", code)
		}
		if code, _ := c.do("", "GET", post, nil); code != http.StatusNotFound {
			t.Errorf("read after delete: %d", code)
		}
	})
}

func TestBlogExpandOwner(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", dbURL)
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		c := client{t, app.Handler()}

		alice, aliceID := c.register("alice@example.com")
		_, out := c.do(alice, "POST", "/api/collections/posts/records", map[string]any{"title": "Hello", "owner_id": "forged"})
		path := "/api/collections/posts/records/" + out["id"].(string) + "?expand=owner_id"

		code, out := c.do(alice, "GET", path, nil)
		ex, _ := out["expand"].(map[string]any)
		owner, _ := ex["owner_id"].(map[string]any)
		if code != http.StatusOK || out["owner_id"] != aliceID || owner["email"] != "alice@example.com" {
			t.Fatalf("signed-in expand: %d %v", code, out)
		}
		if _, leaked := owner["password"]; leaked {
			t.Error("password leaked in expanded owner")
		}
		if code, out := c.do("", "GET", path, nil); code != http.StatusOK || out["expand"] != nil {
			t.Fatalf("anonymous expand must omit the owner: %d %v", code, out)
		}
	})
}

func TestBlogMyPostsRoute(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", dbURL)
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		c := client{t, app.Handler()}

		alice, _ := c.register("alice@example.com")
		bob, _ := c.register("bob@example.com")
		for _, p := range []struct{ token, title string }{{alice, "a1"}, {alice, "a2"}, {bob, "b1"}} {
			if code, out := c.do(p.token, "POST", "/api/collections/posts/records", map[string]any{"title": p.title, "owner_id": "forged"}); code != http.StatusCreated && code != http.StatusOK {
				t.Fatalf("create: %d %v", code, out)
			}
		}
		if code, _ := c.do("", "GET", "/api/my/posts", nil); code != http.StatusUnauthorized {
			t.Errorf("anonymous: %d", code)
		}
		req := httptest.NewRequest("GET", "/api/my/posts?limit=1", nil)
		req.Header.Set("Authorization", "Bearer "+alice)
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		var posts []Post
		json.Unmarshal(rec.Body.Bytes(), &posts)
		if rec.Code != http.StatusOK || len(posts) != 1 || !strings.HasPrefix(posts[0].Title, "a") {
			t.Errorf("limit=1: %d %s", rec.Code, rec.Body)
		}
		req = httptest.NewRequest("GET", "/api/my/posts", nil)
		req.Header.Set("Authorization", "Bearer "+bob)
		rec = httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		posts = nil
		json.Unmarshal(rec.Body.Bytes(), &posts)
		if len(posts) != 1 || posts[0].Title != "b1" {
			t.Errorf("bob: %s", rec.Body)
		}
	})
}

func TestBlogAvatar(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		dir := t.TempDir()
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", dbURL)
		t.Setenv("STORAGE_PATH", dir)
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		c := client{t, app.Handler()}
		alice, aliceID := c.register("alice@example.com")
		bob, _ := c.register("bob@example.com")

		patch := func(token, id, filename, data string) (int, map[string]any) {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			w, _ := mw.CreateFormFile("avatar", filename)
			w.Write([]byte(data))
			mw.Close()
			req := httptest.NewRequest("PATCH", "/api/collections/users/records/"+id, &buf)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.Handler().ServeHTTP(rec, req)
			var out map[string]any
			json.Unmarshal(rec.Body.Bytes(), &out)
			return rec.Code, out
		}
		png := "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 20)
		code, out := patch(alice, aliceID, "me.png", png)
		avatar, _ := out["avatar"].(map[string]any)
		if code != http.StatusOK || avatar["name"] != "me.png" || avatar["type"] != "image/png" {
			t.Fatalf("upload: %d %v", code, out)
		}
		if code, _ := patch(alice, aliceID, "me.txt", "plain text"); code != http.StatusBadRequest {
			t.Errorf("wrong type: %d", code)
		}
		if code, _ := patch(bob, aliceID, "me.png", png); code != http.StatusNotFound {
			t.Errorf("other user's avatar: %d", code)
		}
		var n int
		filepath.WalkDir(dir, func(_ string, d fs.DirEntry, _ error) error {
			if !d.IsDir() {
				n++
			}
			return nil
		})
		if n != 1 {
			t.Errorf("stored files = %d, want 1", n)
		}
	})
}

func TestBlogCSVExportAndImport(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", dbURL)
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		c := client{t, app.Handler()}
		alice, _ := c.register("alice@example.com")

		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "posts.csv")
		fw.Write([]byte("id,title,body\n,First,Hello\n,Second,World\n"))
		mw.Close()
		req := httptest.NewRequest("POST", "/api/posts/import", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+alice)
		rec := httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"created":2`) {
			t.Fatalf("import: %d %s", rec.Code, rec.Body)
		}

		req = httptest.NewRequest("GET", "/api/posts/export", nil)
		req.Header.Set("Authorization", "Bearer "+alice)
		rec = httptest.NewRecorder()
		app.Handler().ServeHTTP(rec, req)
		lines := strings.Split(strings.TrimSpace(rec.Body.String()), "\n")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv" || len(lines) != 3 ||
			lines[0] != "id,title,body,owner_id" || !strings.Contains(lines[1], ",First,Hello,") {
			t.Errorf("export: %d %v %q", rec.Code, rec.Header(), rec.Body)
		}
		if code, _ := c.do("", "GET", "/api/posts/export", nil); code != http.StatusUnauthorized {
			t.Errorf("anonymous export: %d", code)
		}
	})
}

func TestGitHubLogin(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
		t.Setenv("DB_URL", "sqlite::memory:")
		t.Setenv("APP_URL", "http://localhost:8080")
		t.Setenv("GITHUB_CLIENT_ID", "")
		t.Setenv("GITHUB_CLIENT_SECRET", "")
		if enabled {
			t.Setenv("GITHUB_CLIENT_ID", "id")
			t.Setenv("GITHUB_CLIENT_SECRET", "secret")
		}
		app, err := orbit.New()
		if err != nil {
			t.Fatal(err)
		}
		Setup(app)
		stop, err := app.Start(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		c := client{t, app.Handler()}
		code, _ := c.do("", "GET", "/oauth", nil)
		if enabled != (code == http.StatusOK) {
			t.Errorf("enabled=%v: GET /oauth = %d", enabled, code)
		}
		stop()
	}
}
