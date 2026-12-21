package orbit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUserCan(t *testing.T) {
	publish, pin := Permission("posts.publish"), Permission("posts.pin")
	app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	app.Grant("editor", publish)
	editor := app.grants.Bind(User{Role: "editor"})
	if !editor.Can(publish) || editor.Can(pin) {
		t.Fatal("editor must hold only posts.publish")
	}
	if app.grants.Bind(User{Role: "reader"}).Can(publish) {
		t.Fatal("role without grants must hold nothing")
	}
	var anonymous *User
	if anonymous.Can(publish) {
		t.Fatal("anonymous must hold nothing")
	}
}

func TestPermissionsInRuleAndHook(t *testing.T) {
	publish, pin := Permission("posts.publish"), Permission("posts.pin")
	reader, editor, junior := Role("reader"), Role("editor"), Role("junior")

	app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	app.Grant(editor, publish, pin)
	app.Grant(junior, publish)
	app.Roles(reader, editor, junior)
	app.DefaultRole(reader)
	app.Permissions(publish, pin)
	app.Collection("posts", Fields{"title": String()})
	app.CreateRule("posts", func(c *Ctx) bool { return c.User.Can(publish) })
	app.BeforeCreate("posts", func(c *Ctx, _ *Record) error {
		if !c.User.Can(pin) {
			return errors.New("cannot pin")
		}
		return nil
	})
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	h := app.Handler()

	register := func(email string, role Role) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/auth/register", strings.NewReader(`{"email":"`+email+`","password":"correct horse battery"}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		var reg struct {
			Token string `json:"access_token"`
		}
		json.Unmarshal(rec.Body.Bytes(), &reg)
		if reg.Token == "" {
			t.Fatalf("register: %d %s", rec.Code, rec.Body)
		}
		if err := app.store.Exec(context.Background(), `UPDATE users SET role_id = ? WHERE email = ?`, string(role), email); err != nil {
			t.Fatal(err)
		}
		return reg.Token
	}
	create := func(token string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/collections/posts/records", strings.NewReader(`{"title":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := create(""); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("anonymous: %d", code)
	}
	if code := create(register("r@example.com", reader)); code != http.StatusForbidden {
		t.Fatalf("reader: %d", code)
	}
	if code := create(register("j@example.com", junior)); code == http.StatusCreated || code == http.StatusForbidden {
		t.Fatalf("junior must pass the rule and fail in the hook: %d", code)
	}
	if code := create(register("e@example.com", editor)); code != http.StatusCreated {
		t.Fatalf("editor: %d", code)
	}
}

func TestStartupRejectsBadGrants(t *testing.T) {
	publish := Permission("posts.publish")
	newDeclared := func() *App {
		app, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
		app.Roles(Role("user"))
		app.DefaultRole(Role("user"))
		return app
	}

	t.Run("undeclared permission", func(t *testing.T) {
		app := newDeclared()
		app.Grant("user", publish)
		_, err := app.Start(context.Background())
		if err == nil || !strings.Contains(err.Error(), `"posts.publish"`) {
			t.Fatalf("err: %v", err)
		}
	})
	t.Run("undeclared role", func(t *testing.T) {
		app := newDeclared()
		app.Grant("ghost", publish)
		app.Permissions(publish)
		_, err := app.Start(context.Background())
		if err == nil || !strings.Contains(err.Error(), `"ghost"`) {
			t.Fatalf("err: %v", err)
		}
	})
}

func TestGrantsAreKeptPerApp(t *testing.T) {
	publish := Permission("posts.publish")
	a, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	b, _ := newApp(config{Port: "0", DBURL: "sqlite::memory:", JWTSecret: testSecret})
	a.Grant("editor", publish)
	if !a.grants.Bind(User{Role: "editor"}).Can(publish) {
		t.Fatal("app a must grant publish")
	}
	if b.grants.Bind(User{Role: "editor"}).Can(publish) {
		t.Fatal("app b must not see the grants of app a")
	}
}
