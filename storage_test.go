package orbit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func storageApp(t *testing.T, path string) *App {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret, StoragePath: path})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	return app
}

type memStorage struct {
	mu    sync.Mutex
	files map[string]string
}

func (m *memStorage) Put(_ context.Context, key string, r io.Reader, _ string) error {
	b, err := io.ReadAll(r)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = string(b)
	return err
}

func (m *memStorage) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.files[key]
	if !ok {
		return nil, ErrFileNotFound
	}
	return io.NopCloser(strings.NewReader(v)), nil
}

func (m *memStorage) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

func TestCtxStorageDefaultsToLocalDisk(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	app := storageApp(t, dir)
	app.HandleFunc("PUT /f", func(w http.ResponseWriter, r *http.Request) {
		if err := CtxFrom(r).Storage.Put(r.Context(), "a/b.txt", r.Body, "text/plain"); err != nil {
			http.Error(w, err.Error(), 500)
		}
	})
	app.HandleFunc("GET /f", func(w http.ResponseWriter, r *http.Request) {
		f, err := CtxFrom(r).Storage.Get(r.Context(), "a/b.txt")
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		defer f.Close()
		io.Copy(w, f)
	})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	h := app.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("PUT", "/f", strings.NewReader("data")))
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/f", nil))
	if rec.Body.String() != "data" {
		t.Fatalf("get: %q", rec.Body)
	}
	r, err := app.storage.Get(context.Background(), "a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
}

func TestStorageCanBeReplaced(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	app := storageApp(t, dir)
	mem := &memStorage{files: map[string]string{}}
	app.Storage(mem)
	app.Collection("notes", Fields{"title": String()})
	app.CreateRule("notes", func(*Ctx) bool { return true })
	app.BeforeCreate("notes", func(c *Ctx, r *Record) error {
		return c.Storage.Put(c.Request.Context(), "from-hook", strings.NewReader("hook"), "")
	})
	app.HandleFunc("PUT /f", func(w http.ResponseWriter, r *http.Request) {
		CtxFrom(r).Storage.Put(r.Context(), "custom", r.Body, "")
	})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	h := app.Handler()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("PUT", "/f", strings.NewReader("x")))
	req := httptest.NewRequest("POST", "/api/collections/notes/records", strings.NewReader(`{"title":"t"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if mem.files["custom"] != "x" || mem.files["from-hook"] != "hook" {
		t.Fatalf("replacement storage not used: %v", mem.files)
	}
}

func TestStoragePathFromEnvironment(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	t.Setenv("STORAGE_PATH", "/somewhere")
	cfg, err := loadConfig()
	if err != nil || cfg.StoragePath != "/somewhere" {
		t.Fatalf("%v %q", err, cfg.StoragePath)
	}
	t.Setenv("STORAGE_PATH", "")
	cfg, _ = loadConfig()
	if cfg.StoragePath != "./orbit-files" {
		t.Fatalf("default %q", cfg.StoragePath)
	}
}
