package auth

import (
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func change(e *env, token, current, next string) (int, map[string]any) {
	return e.do("POST", "/api/auth/change-password", token, map[string]any{"current_password": current, "new_password": next})
}

func TestChangePassword(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		code, other := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"})
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		cur := str(reg, "access_token")

		if code, _ := change(e, "", "correct horse", "new password"); code != 401 {
			t.Fatalf("no token: %d", code)
		}
		_, failed := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "nope nope"})
		code, out := change(e, cur, "wrong password", "new password")
		if code != 400 || out["error"] != failed["error"] {
			t.Fatalf("wrong current: %d %v", code, out)
		}
		if code, _ := change(e, cur, "correct horse", "short"); code != 400 {
			t.Fatalf("weak: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"}); code != 200 {
			t.Fatalf("password changed by rejected request: %d", code)
		}
		if code, out := change(e, cur, "correct horse", "new password"); code != 200 {
			t.Fatalf("change: %d %v", code, out)
		}

		if code, _ := e.do("GET", "/api/auth/me", cur, nil); code != 200 {
			t.Fatalf("current session: %d", code)
		}
		if code, _ := e.do("GET", "/api/auth/me", str(other, "access_token"), nil); code != 401 {
			t.Fatalf("other session: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": str(other, "refresh_token")}); code != 401 {
			t.Fatalf("other refresh: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": str(reg, "refresh_token")}); code != 200 {
			t.Fatalf("current refresh: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"}); code != 401 {
			t.Fatalf("old password: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "new password"}); code != 200 {
			t.Fatalf("new password: %d", code)
		}
	})
}

func TestChangePasswordPasswordless(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		insertPasswordless(t, e, s, "plug@x.io")
		rows, err := s.Select(ctx, UsersCollection, store.Query{Filter: store.Eq("email", "plug@x.io"), Limit: 1})
		if err != nil || len(rows) != 1 {
			t.Fatal(err)
		}
		session, err := e.svc.startSession(ctx, rows[0].String("id"))
		if err != nil {
			t.Fatal(err)
		}
		tok, err := e.svc.tokens(ctx, session, rows[0].String("id"))
		if err != nil {
			t.Fatal(err)
		}
		if code, out := change(e, tok.Access, "", "first password"); code != 200 {
			t.Fatalf("first password: %d %v", code, out)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "plug@x.io", "password": "first password"}); code != 200 {
			t.Fatalf("login: %d", code)
		}
		if code, _ := change(e, tok.Access, "wrong password", "second password"); code != 400 {
			t.Fatalf("now requires current: %d", code)
		}
	})
}

func TestDeleteAccountRemovesIdentities(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		id := str(reg["user"].(map[string]any), "id")
		if err := s.Exec(ctx, `CREATE TABLE _orbit_oauth_identities (provider TEXT, subject TEXT, user_id TEXT)`); err != nil {
			t.Fatal(err)
		}
		if err := s.Exec(ctx, `INSERT INTO _orbit_oauth_identities (provider, subject, user_id) VALUES ('p', 's', ?)`, id); err != nil {
			t.Fatal(err)
		}
		if code, out := e.do("DELETE", "/api/auth/me", str(reg, "access_token"), map[string]any{"password": "correct horse"}); code != 204 {
			t.Fatalf("delete: %d %v", code, out)
		}
		if n, err := s.Count(ctx, "_orbit_oauth_identities", store.All()); err != nil || n != 0 {
			t.Fatalf("identities left: %d %v", n, err)
		}
	})
}
