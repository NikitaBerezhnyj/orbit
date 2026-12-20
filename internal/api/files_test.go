package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type memFiles struct {
	mu      sync.Mutex
	m       map[string]string
	failDel bool
}

func (f *memFiles) Put(_ context.Context, key string, r io.Reader, _ string) error {
	b, err := io.ReadAll(r)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[key] = string(b)
	return err
}

func (f *memFiles) Get(_ context.Context, key string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.m[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(v)), nil
}

func (f *memFiles) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failDel {
		return errors.New("disk on fire")
	}
	delete(f.m, key)
	return nil
}

func (f *memFiles) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.m)
}

var png = "\x89PNG\r\n\x1a\n" + strings.Repeat("x", 40)

type part struct{ name, filename, data string }

func (e *env) multipart(method, path string, parts ...part) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename == "" {
			mw.WriteField(p.name, p.data)
			continue
		}
		w, _ := mw.CreateFormFile(p.name, p.filename)
		w.Write([]byte(p.data))
	}
	mw.Close()
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func filesEnv(t *testing.T, s *store.Store, hooks func(*Hooks)) *env {
	t.Helper()
	docs, err := schema.New("docs", schema.Fields{
		"title": schema.String(),
		"views": schema.Int(),
		"scan":  schema.File().Required().MaxSize(100).Types("image/png"),
		"extra": schema.File(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return newEnvHooks(t, s, func(r *Rules) {
		all := func(*Ctx) store.Filter { return store.All() }
		r.Set(Read, "docs", all)
		r.Set(Update, "docs", all)
		r.Set(Delete, "docs", all)
		r.SetCreate("docs", func(*Ctx) bool { return true })
		r.SetCreate("posts", func(*Ctx) bool { return true })
	}, hooks, docs)
}

func TestFileUploadReplaceAndDelete(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := filesEnv(t, s, func(*Hooks) {})
		code, out := e.multipart("POST", "/api/collections/docs/records", part{"title", "", "a"}, part{"views", "", "7"}, part{"scan", "../dir/my scan.png", png})
		if code != http.StatusCreated {
			t.Fatalf("create %d %v", code, out)
		}
		id := out["id"].(string)
		scan := out["scan"].(map[string]any)
		if scan["name"] != "my scan.png" || scan["size"] != float64(len(png)) || scan["type"] != "image/png" || scan["url"] != "/api/files/docs/"+id+"/scan" {
			t.Fatalf("scan = %v", scan)
		}
		if _, has := scan["key"]; has || out["extra"] != nil || out["views"] != float64(7) {
			t.Fatalf("out = %v", out)
		}
		var oldKey string
		for k, v := range e.files.m {
			if v != png || !strings.HasPrefix(k, "docs/"+id+"/") || !strings.HasSuffix(k, "-my_scan.png") {
				t.Fatalf("stored %q", k)
			}
			oldKey = k
		}
		if len(e.files.m) != 1 {
			t.Fatalf("files = %v", e.files.m)
		}

		code, out = e.do("", "GET", "/api/collections/docs/records/"+id, "")
		if code != http.StatusOK || out["scan"].(map[string]any)["name"] != "my scan.png" {
			t.Fatalf("get %d %v", code, out)
		}

		code, out = e.multipart("PATCH", "/api/collections/docs/records/"+id, part{"scan", "new.png", png + "y"}, part{"extra", "e.txt", "hello"})
		if code != http.StatusOK || out["scan"].(map[string]any)["name"] != "new.png" || out["extra"].(map[string]any)["type"] != "text/plain" {
			t.Fatalf("patch %d %v", code, out)
		}
		if _, still := e.files.m[oldKey]; still || e.files.count() != 2 {
			t.Fatalf("old file kept: %v", e.files.m)
		}

		code, out = e.do("", "PATCH", "/api/collections/docs/records/"+id, `{"title":"t","extra":null}`)
		if code != http.StatusOK || out["extra"] != nil || e.files.count() != 1 {
			t.Fatalf("clear %d %v %v", code, out, e.files.m)
		}

		if code, _ := e.do("", "DELETE", "/api/collections/docs/records/"+id, ""); code != http.StatusNoContent {
			t.Fatalf("delete %d", code)
		}
		if e.files.count() != 0 {
			t.Fatalf("files left: %v", e.files.m)
		}
	})
}

func TestFileBadRequests(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := filesEnv(t, s, func(*Hooks) {})
		url := "/api/collections/docs/records"
		cases := map[string][]part{
			"too large":        {{"scan", "a.png", png + strings.Repeat("x", 100)}},
			"wrong type":       {{"scan", "a.png", "just text"}},
			"missing":          {{"title", "", "no file"}},
			"two files":        {{"scan", "a.png", png}, {"scan", "b.png", png}},
			"not a file field": {{"scan", "a.png", png}, {"title", "t.png", png}},
			"text for file":    {{"scan", "", "text"}},
			"bad int":          {{"scan", "a.png", png}, {"views", "", "x"}},
		}
		for name, parts := range cases {
			if code, out := e.multipart("POST", url, parts...); code != http.StatusBadRequest {
				t.Errorf("%s: %d %v", name, code, out)
			}
		}
		if code, _ := e.do("", "POST", url, `{"title":"json"}`); code != http.StatusBadRequest {
			t.Errorf("json without file: %d", code)
		}
		if code, _ := e.do("", "POST", url, `{"scan":"x.png"}`); code != http.StatusBadRequest {
			t.Errorf("json file value: %d", code)
		}
		if code, _ := e.multipart("POST", "/api/collections/posts/records", part{"title", "", "t"}, part{"avatar", "a.png", png}); code != http.StatusBadRequest {
			t.Errorf("file to collection without file field: %d", code)
		}
		if e.files.count() != 0 {
			t.Errorf("rejected requests stored %v", e.files.m)
		}
	})
}

func TestFileRollbackLeavesNoFile(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := filesEnv(t, s, func(h *Hooks) {
			h.Add(BeforeCreate, "docs", func(*Ctx, *store.Record) error { return errors.New("no") })
			h.Add(BeforeUpdate, "docs", func(_ *Ctx, r *store.Record) error {
				if (*r)["title"] == "boom" {
					return errors.New("no")
				}
				return nil
			})
		})
		if code, _ := e.multipart("POST", "/api/collections/docs/records", part{"scan", "a.png", png}); code != http.StatusBadRequest || e.files.count() != 0 {
			t.Fatalf("create: %d %v", code, e.files.m)
		}
		id := "seed"
		meta := schema.FileMeta{Key: "docs/seed/old.png", Name: "old.png", Size: 1, Type: "image/png"}
		e.files.m[meta.Key] = "old"
		now := "2026-01-01T00:00:00Z"
		if err := s.Insert(context.Background(), "docs", store.Record{"id": id, "scan": meta.Encode(), "created_at": now, "updated_at": now}); err != nil {
			t.Fatal(err)
		}
		code, _ := e.multipart("PATCH", "/api/collections/docs/records/"+id, part{"title", "", "boom"}, part{"scan", "n.png", png})
		if code != http.StatusBadRequest || e.files.count() != 1 || e.files.m[meta.Key] != "old" {
			t.Fatalf("update: %d %v", code, e.files.m)
		}
		if code, _ := e.multipart("PATCH", "/api/collections/docs/records/missing", part{"scan", "n.png", png}); code != http.StatusNotFound || e.files.count() != 1 {
			t.Fatalf("missing record: %d %v", code, e.files.m)
		}
	})
}

func TestFileDeleteFailureIsOnlyLogged(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := filesEnv(t, s, func(*Hooks) {})
		_, out := e.multipart("POST", "/api/collections/docs/records", part{"scan", "a.png", png})
		e.files.failDel = true
		if code, _ := e.do("", "DELETE", "/api/collections/docs/records/"+out["id"].(string), ""); code != http.StatusNoContent {
			t.Fatalf("delete %d", code)
		}
		if code, _ := e.do("", "GET", "/api/collections/docs/records/"+out["id"].(string), ""); code != http.StatusNotFound {
			t.Fatalf("record survived: %d", code)
		}
	})
}

func (e *env) fetch(token, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func TestServeFiles(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		docs, err := schema.New("docs", schema.Fields{"title": schema.String(), "scan": schema.File(), "extra": schema.File()})
		if err != nil {
			t.Fatal(err)
		}
		e := newEnvHooks(t, s, func(r *Rules) {
			r.Set(Read, "docs", func(c *Ctx) store.Filter {
				if c.User == nil {
					return store.Eq("title", "public")
				}
				return store.All()
			})
		}, func(*Hooks) {}, docs)
		now := "2026-01-01T00:00:00Z"
		seed := func(id, title, name, typ, data string) {
			meta := schema.FileMeta{Key: "docs/" + id + "/f", Name: name, Size: int64(len(data)), Type: typ}
			e.files.m[meta.Key] = data
			rec := store.Record{"id": id, "title": title, "scan": meta.Encode(), "created_at": now, "updated_at": now}
			if err := s.Insert(context.Background(), "docs", rec); err != nil {
				t.Fatal(err)
			}
		}
		seed("pub", "public", "a b.png", "image/png", png)
		seed("priv", "private", "p.png", "image/png", png)
		seed("html", "public", "x.html", "text/html", "<script>1</script>")
		seed("svg", "public", "x.svg", "image/svg+xml", "<svg/>")
		seed("gone", "public", "g.png", "image/png", png)
		delete(e.files.m, "docs/gone/f")
		if err := s.Insert(context.Background(), "docs", store.Record{"id": "empty", "title": "public", "created_at": now, "updated_at": now}); err != nil {
			t.Fatal(err)
		}
		token, _ := e.register("u@example.com")

		rec := e.fetch("", "/api/files/docs/pub/scan")
		h := rec.Header()
		if rec.Code != 200 || rec.Body.String() != png || h.Get("Content-Type") != "image/png" ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Disposition") != `attachment; filename="a b.png"` {
			t.Fatalf("anonymous visible: %d %v", rec.Code, h)
		}
		if rec := e.fetch("", "/api/files/docs/priv/scan"); rec.Code != 404 {
			t.Fatalf("anonymous hidden: %d", rec.Code)
		}
		if rec := e.fetch(token, "/api/files/docs/priv/scan"); rec.Code != 200 || rec.Body.String() != png {
			t.Fatalf("signed in hidden: %d", rec.Code)
		}
		if rec := e.fetch("", "/api/files/docs/pub/scan?inline=1"); !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
			t.Fatalf("inline: %v", rec.Header())
		}
		for _, id := range []string{"html", "svg"} {
			rec := e.fetch("", "/api/files/docs/"+id+"/scan?inline=1")
			if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
				t.Fatalf("%s inline: %d %v", id, rec.Code, rec.Header())
			}
		}
		for _, p := range []string{
			"/api/files/docs/empty/scan", "/api/files/docs/gone/scan", "/api/files/docs/nope/scan",
			"/api/files/docs/pub/extra", "/api/files/docs/pub/title", "/api/files/nope/pub/scan",
		} {
			if rec := e.fetch(token, p); rec.Code != 404 {
				t.Errorf("%s: %d", p, rec.Code)
			}
		}
	})
}
