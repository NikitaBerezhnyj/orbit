package orbit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type category struct {
	ID   string
	Name string
}

type article struct {
	ID          string
	CreatedAt   time.Time
	Title       string
	Body        *string
	ViewCount   int
	Score       float64
	Published   bool
	PublishedAt time.Time `orbit:"published_at"`
	Cat         string    `orbit:"category_id"`
}

func typedApp(t *testing.T, dbURL string) *App {
	t.Helper()
	app, err := newApp(config{Port: "0", DBURL: dbURL, JWTSecret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	app.Roles(Role("user"))
	app.DefaultRole(Role("user"))
	app.Collection("categories", Fields{"name": String().Required()})
	app.Collection("articles", Fields{
		"title":        String().Required(),
		"body":         String(),
		"view_count":   Int().Default(7),
		"score":        Float(),
		"published":    Bool(),
		"published_at": Time(),
		"category_id":  Relation("categories").OnDelete(SetNull),
	})
	return app
}

func start(t *testing.T, app *App) *Ctx {
	t.Helper()
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	return &Ctx{DB: api.NewDB(app.store)}
}

func TestTypedOperations(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		app := typedApp(t, dbURL)
		cats := Typed[category](app, "categories")
		arts := Typed[article](app, "articles")
		c := start(t, app)

		cat := &category{Name: "news"}
		if err := cats.Create(c, cat); err != nil || cat.ID == "" {
			t.Fatalf("create category: %v %+v", err, cat)
		}

		when := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
		body := "text"
		a := &article{Title: "hi", Body: &body, Score: 1.5, Published: true, PublishedAt: when, Cat: cat.ID}
		if err := arts.Create(c, a); err != nil {
			t.Fatal(err)
		}
		if a.ID == "" || a.CreatedAt.IsZero() || a.ViewCount != 0 {
			t.Fatalf("create did not fill the struct: %+v", a)
		}

		got, err := arts.Get(c, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "hi" || *got.Body != "text" || got.Score != 1.5 || !got.Published || !got.PublishedAt.Equal(when) || got.Cat != cat.ID {
			t.Fatalf("get: %+v", got)
		}

		empty := &article{Title: "no relation"}
		if err := arts.Create(c, empty); err != nil {
			t.Fatalf("empty relation must be null: %v", err)
		}
		if got, _ := arts.Get(c, empty.ID); got.Body != nil || got.Cat != "" || got.Published || !got.PublishedAt.IsZero() {
			t.Fatalf("nulls: %+v", got)
		}

		got.Title, got.Published, got.Body = "renamed", true, &body
		if err := arts.Update(c, got.ID, got); err != nil || got.Title != "renamed" || !got.Published {
			t.Fatalf("update: %v %+v", err, got)
		}
		if again, _ := arts.Get(c, got.ID); again.Title != "renamed" || *again.Body != "text" {
			t.Fatalf("update not stored: %+v", again)
		}

		for i, title := range []string{"b", "c", "d"} {
			if err := arts.Create(c, &article{Title: title, ViewCount: i}); err != nil {
				t.Fatal(err)
			}
		}
		list, err := arts.List(c, Query{Filter: Gte("view_count", 1), Sort: []string{"-view_count"}})
		if err != nil || len(list) != 2 || list[0].Title != "d" || list[1].Title != "c" {
			t.Fatalf("filter and sort: %v %+v", err, list)
		}
		list, err = arts.List(c, Query{Sort: []string{"title"}, Limit: 2, Offset: 1})
		if err != nil || len(list) != 2 || list[0].Title != "c" || list[1].Title != "d" {
			t.Fatalf("limit and offset: %v %+v", err, list)
		}
		if all, _ := arts.List(c, Query{}); len(all) != 5 {
			t.Fatalf("list all: %d", len(all))
		}

		if err := arts.Delete(c, a.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := arts.Get(c, a.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("get deleted: %v", err)
		}
		if err := arts.Delete(c, a.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("delete missing: %v", err)
		}
		if err := arts.Update(c, a.ID, &article{Title: "x"}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("update missing: %v", err)
		}
	})
}

func TestTypedValidation(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		app := typedApp(t, dbURL)
		arts := Typed[article](app, "articles")
		c := start(t, app)
		if err := arts.Create(c, &article{}); err == nil || !strings.Contains(err.Error(), "title is required") {
			t.Fatalf("required: %v", err)
		}
		if err := arts.Create(c, &article{Title: "x", Cat: "missing"}); err == nil {
			t.Fatal("dangling relation must fail")
		}
		if _, err := arts.Get(c, "nope"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("get: %v", err)
		}
	})
}

func TestTypedDefaultAndTagNaming(t *testing.T) {
	for name, want := range map[string]string{"ID": "id", "OwnerID": "owner_id", "CreatedAt": "created_at", "Title": "title", "HTTPCode": "http_code", "View2Count": "view2_count"} {
		if got := snakeCase(name); got != want {
			t.Errorf("snakeCase(%s) = %s, want %s", name, got, want)
		}
	}
	type renamed struct {
		Heading string `orbit:"title"`
	}
	app := typedApp(t, "sqlite::memory:")
	v := Typed[renamed](app, "articles")
	c := start(t, app)
	r := &renamed{Heading: "tagged"}
	if err := v.Create(c, r); err != nil {
		t.Fatal(err)
	}
	if got, _ := v.Get(c, "x"); got != nil {
		t.Fatal("unexpected record")
	}
	rows, _ := c.DB.Select(context.Background(), "articles", Query{})
	if len(rows) != 1 || rows[0].String("title") != "tagged" {
		t.Fatalf("tag mapping: %v", rows)
	}
}

func TestTypedStartupErrors(t *testing.T) {
	type unknownField struct{ Nope string }
	type wrongType struct{ Title int }
	type wrongBool struct{ Published string }
	type wrongRelation struct {
		Cat int `orbit:"category_id"`
	}
	type wrongTime struct{ PublishedAt string }
	for name, tc := range map[string]struct {
		register func(*App)
		want     string
	}{
		"missing field":  {func(a *App) { Typed[unknownField](a, "articles") }, `no field "nope"`},
		"wrong string":   {func(a *App) { Typed[wrongType](a, "articles") }, `"title"`},
		"wrong bool":     {func(a *App) { Typed[wrongBool](a, "articles") }, `"published"`},
		"wrong relation": {func(a *App) { Typed[wrongRelation](a, "articles") }, `"category_id"`},
		"wrong time":     {func(a *App) { Typed[wrongTime](a, "articles") }, `"published_at"`},
		"unknown":        {func(a *App) { Typed[category](a, "ghosts") }, `"ghosts"`},
		"not a struct":   {func(a *App) { Typed[string](a, "articles") }, "needs a struct"},
	} {
		t.Run(name, func(t *testing.T) {
			storetest.EachURL(t, func(t *testing.T, dbURL string) {
				app := typedApp(t, dbURL)
				tc.register(app)
				stop, err := app.Start(context.Background())
				if err == nil {
					stop()
					t.Fatal("Start must fail")
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error %q lacks %q", err, tc.want)
				}
			})
		})
	}
}

func TestTypedViewBeforeStart(t *testing.T) {
	app := typedApp(t, "sqlite::memory:")
	v := Typed[category](app, "categories")
	if err := v.Create(&Ctx{}, &category{Name: "x"}); err == nil {
		t.Fatal("must fail before Start")
	}
}

func TestTypedHooks(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		app := typedApp(t, dbURL)
		arts := Typed[article](app, "articles")
		var events []string
		arts.BeforeCreate(func(c *Ctx, a *article) error {
			if a.Title == "forbidden" {
				return errors.New("no")
			}
			if a.ID == "" || a.CreatedAt.IsZero() {
				t.Errorf("before create sees no storage fields: %+v", a)
			}
			a.Title = strings.ToUpper(a.Title)
			a.Published = true
			a.ViewCount += 100
			return nil
		})
		arts.AfterCreate(func(c *Ctx, a *article) error { events = append(events, "created "+a.Title); return nil })
		arts.BeforeUpdate(func(c *Ctx, a *article) error {
			if a.Title == "locked" {
				return errors.New("locked")
			}
			a.Score = 9
			return nil
		})
		arts.AfterUpdate(func(c *Ctx, a *article) error { events = append(events, "updated "+a.Title); return nil })
		arts.BeforeDelete(func(c *Ctx, a *article) error {
			if a.Title == "KEEP" {
				return errors.New("keep")
			}
			return nil
		})
		arts.AfterDelete(func(c *Ctx, a *article) error { events = append(events, "deleted "+a.Title); return nil })
		start(t, app)
		app.CreateRule("articles", func(*Ctx) bool { return true })
		app.UpdateRule("articles", func(*Ctx) Filter { return Allow() })
		app.DeleteRule("articles", func(*Ctx) Filter { return Allow() })
		app.ReadRule("articles", func(*Ctx) Filter { return Allow() })
		h := app.Handler()

		do := func(method, path, body string) (int, string) {
			req := httptest.NewRequest(method, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			return w.Code, w.Body.String()
		}
		code, out := do("POST", "/api/collections/articles/records", `{"title":"hello"}`)
		if code != http.StatusCreated || !strings.Contains(out, `"HELLO"`) || !strings.Contains(out, `"published":true`) || !strings.Contains(out, `"view_count":107`) {
			t.Fatalf("mutating hook: %d %s", code, out)
		}
		id := out[strings.Index(out, `"id":"`)+6:]
		id = id[:strings.Index(id, `"`)]
		if code, out := do("POST", "/api/collections/articles/records", `{"title":"forbidden"}`); code != http.StatusBadRequest || !strings.Contains(out, "no") {
			t.Fatalf("aborting hook: %d %s", code, out)
		}
		if code, out := do("PATCH", "/api/collections/articles/records/"+id, `{"title":"new"}`); code != http.StatusOK || !strings.Contains(out, `"score":9`) {
			t.Fatalf("update hook: %d %s", code, out)
		}
		if code, _ := do("PATCH", "/api/collections/articles/records/"+id, `{"title":"locked"}`); code != http.StatusBadRequest {
			t.Fatalf("aborting update hook: %d", code)
		}
		if code, _ := do("DELETE", "/api/collections/articles/records/"+id, ""); code != http.StatusNoContent {
			t.Fatalf("delete: %d", code)
		}
		_, out = do("POST", "/api/collections/articles/records", `{"title":"keep"}`)
		keep := out[strings.Index(out, `"id":"`)+6:]
		keep = keep[:strings.Index(keep, `"`)]
		if code, _ := do("DELETE", "/api/collections/articles/records/"+keep, ""); code != http.StatusBadRequest {
			t.Fatalf("aborting delete hook: %d", code)
		}
		want := "created HELLO,updated new,deleted new,created KEEP"
		if got := strings.Join(events, ","); got != want {
			t.Fatalf("events %q, want %q", got, want)
		}
	})
}
