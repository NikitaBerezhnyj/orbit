package auth

import (
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

var emailLink = regexp.MustCompile(`http://app\.test/confirm-email\?token=(\S+)`)

func emailToken(t *testing.T, m mail.Message) string {
	t.Helper()
	g := emailLink.FindStringSubmatch(m.Text)
	if g == nil {
		t.Fatalf("no confirmation link in %q", m.Text)
	}
	tok, err := url.QueryUnescape(g[1])
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func requestEmail(e *env, access, email, password string) (int, map[string]any) {
	return e.do("POST", "/api/auth/change-email", access, map[string]any{"email": email, "password": password})
}

func confirmEmail(e *env, access, token string) (int, map[string]any) {
	return e.do("POST", "/api/auth/confirm-email-change", access, map[string]any{"token": token})
}

func TestChangeEmail(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		m.next(t)
		code, other := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"})
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		cur := str(reg, "access_token")

		if code, _ := requestEmail(e, "", "b@x.io", "correct horse"); code != 401 {
			t.Fatalf("no token: %d", code)
		}
		if code, _ := requestEmail(e, cur, "b@x.io", "wrong password"); code != 400 {
			t.Fatalf("wrong password: %d", code)
		}
		m.none(t)
		code, out := requestEmail(e, cur, "B@x.io", "correct horse")
		if code != 200 {
			t.Fatalf("request: %d %v", code, out)
		}
		msg := m.next(t)
		if msg.To != "b@x.io" {
			t.Fatalf("mailed %s", msg.To)
		}
		token := emailToken(t, msg)
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "b@x.io", "password": "correct horse"}); code != 401 {
			t.Fatalf("changed before confirmation: %d", code)
		}

		if code, out := confirmEmail(e, "", token); code != 401 {
			t.Fatalf("confirm without session: %d %v", code, out)
		}
		if code, out := confirmEmail(e, cur, token); code != 200 {
			t.Fatalf("confirm: %d %v", code, out)
		}
		_, me := e.do("GET", "/api/auth/me", cur, nil)
		if me["email"] != "b@x.io" || me["verified"] != true {
			t.Fatalf("me: %v", me)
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
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "b@x.io", "password": "correct horse"}); code != 200 {
			t.Fatalf("login new: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"}); code != 401 {
			t.Fatalf("login old: %d", code)
		}
		if code, _ := confirmEmail(e, cur, token); code != 400 {
			t.Fatalf("reused: %d", code)
		}
	})
}

func TestChangeEmailTakenAddress(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		m.next(t)
		e.register("b@x.io", "correct horse")
		m.next(t)
		cur := str(reg, "access_token")

		codeTaken, outTaken := requestEmail(e, cur, "b@x.io", "correct horse")
		m.none(t)
		codeFree, outFree := requestEmail(e, cur, "c@x.io", "correct horse")
		if codeTaken != 200 || codeFree != 200 || outTaken["message"] != outFree["message"] {
			t.Fatalf("taken %d %v, free %d %v", codeTaken, outTaken, codeFree, outFree)
		}
		token := emailToken(t, m.next(t))

		e.register("c@x.io", "correct horse")
		m.next(t)
		code, out := confirmEmail(e, cur, token)
		if code != 400 || out["error"] != "invalid or expired token" {
			t.Fatalf("taken meanwhile: %d %v", code, out)
		}
		_, me := e.do("GET", "/api/auth/me", cur, nil)
		if me["email"] != "a@x.io" {
			t.Fatalf("email changed: %v", me)
		}
	})
}

func TestChangeEmailTokenChecks(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		verify := verifyToken(t, m.next(t))
		cur := str(reg, "access_token")

		e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "a@x.io"})
		reset := tokenFrom(t, m.next(t))
		for name, tok := range map[string]string{"verify": verify, "reset": reset, "garbage": "garbage"} {
			if code, _ := confirmEmail(e, cur, tok); code != 400 {
				t.Fatalf("%s token: %d", name, code)
			}
		}
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": emailTokenFor(t, e, m, cur, "b@x.io")}); code != 400 {
			t.Fatalf("change_email token as verify: %d", code)
		}

		token := emailTokenFor(t, e, m, cur, "c@x.io")
		e.now = e.now.Add(24*time.Hour + time.Second)
		if code, _ := confirmEmail(e, cur, token); code != 401 {
			t.Fatalf("expired session: %d", code)
		}
		code, out := e.do("POST", "/api/auth/login", "", map[string]any{"email": "a@x.io", "password": "correct horse"})
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		if code, _ := confirmEmail(e, str(out, "access_token"), token); code != 400 {
			t.Fatalf("expired: %d", code)
		}
	})
}

func emailTokenFor(t *testing.T, e *env, m *fakeMailer, access, email string) string {
	t.Helper()
	if code, _ := requestEmail(e, access, email, "correct horse"); code != 200 {
		t.Fatalf("request: %d", code)
	}
	return emailToken(t, m.next(t))
}

func TestChangeEmailTokenOfAnotherUser(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		a := e.register("a@x.io", "correct horse")
		m.next(t)
		b := e.register("b@x.io", "correct horse")
		m.next(t)
		token := emailTokenFor(t, e, m, str(a, "access_token"), "c@x.io")
		if code, _ := confirmEmail(e, str(b, "access_token"), token); code != 400 {
			t.Fatalf("other user: %d", code)
		}
	})
}

func TestChangeEmailWithoutMailer(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		reg := e.register("a@x.io", "correct horse")
		if code, _ := requestEmail(e, str(reg, "access_token"), "b@x.io", "correct horse"); code != 404 {
			t.Fatalf("no mailer: %d", code)
		}
	})
}
