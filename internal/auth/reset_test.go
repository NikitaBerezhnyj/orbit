package auth

import (
	"context"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/mail"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

type fakeMailer struct {
	sent chan mail.Message
}

func newFakeMailer() *fakeMailer { return &fakeMailer{sent: make(chan mail.Message, 10)} }

func (f *fakeMailer) Send(_ context.Context, m mail.Message) error {
	f.sent <- m
	return nil
}

func (f *fakeMailer) next(t *testing.T) mail.Message {
	t.Helper()
	select {
	case m := <-f.sent:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no mail sent")
		return mail.Message{}
	}
}

func (f *fakeMailer) none(t *testing.T) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	select {
	case m := <-f.sent:
		t.Fatalf("unexpected mail to %s", m.To)
	default:
	}
}

var tokenInLink = regexp.MustCompile(`http://app\.test/reset-password\?token=(\S+)`)

func resetEnv(t *testing.T, s *store.Store) (*env, *fakeMailer) {
	e := newEnv(t, s)
	m := newFakeMailer()
	e.svc.Mailer = m
	e.svc.AppURL = "http://app.test/"
	return e, m
}

func tokenFrom(t *testing.T, m mail.Message) string {
	t.Helper()
	g := tokenInLink.FindStringSubmatch(m.Text)
	if g == nil {
		t.Fatalf("no reset link in %q", m.Text)
	}
	tok, err := url.QueryUnescape(g[1])
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestPasswordResetFlow(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("ann@x.io", "correct horse")
		m.next(t)
		code, _ := e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "Ann@x.io"})
		if code != 200 {
			t.Fatalf("forgot: %d", code)
		}
		msg := m.next(t)
		if msg.To != "ann@x.io" {
			t.Fatalf("mail to %q", msg.To)
		}
		token := tokenFrom(t, msg)

		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "short"}); code != 400 {
			t.Fatalf("short password: %d", code)
		}
		if code, out := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "brand new pass"}); code != 200 {
			t.Fatalf("reset: %d %v", code, out)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ann@x.io", "password": "correct horse"}); code != 401 {
			t.Fatalf("old password: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ann@x.io", "password": "brand new pass"}); code != 200 {
			t.Fatalf("new password: %d", code)
		}
		if code, _ := e.do("GET", "/api/auth/me", str(reg, "access_token"), nil); code != 401 {
			t.Fatalf("old session survived: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": str(reg, "refresh_token")}); code != 401 {
			t.Fatalf("old refresh token survived: %d", code)
		}
	})
}

func TestResetTokenSingleUse(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		e.register("ann@x.io", "correct horse")
		m.next(t)
		e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "ann@x.io"})
		token := tokenFrom(t, m.next(t))
		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "brand new pass"}); code != 200 {
			t.Fatalf("first use: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "another pass 1"}); code != 400 {
			t.Fatalf("reuse: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ann@x.io", "password": "brand new pass"}); code != 200 {
			t.Fatalf("password changed by reused token: %d", code)
		}
	})
}

func TestResetTokenExpires(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		e.register("ann@x.io", "correct horse")
		m.next(t)
		e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "ann@x.io"})
		token := tokenFrom(t, m.next(t))
		e.now = e.now.Add(time.Hour + time.Second)
		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "brand new pass"}); code != 400 {
			t.Fatalf("expired: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": "garbage", "password": "brand new pass"}); code != 400 {
			t.Fatalf("unknown token: %d", code)
		}
	})
}

func TestForgotPasswordUnknownEmailLooksSame(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		e.register("ann@x.io", "correct horse")
		m.next(t)
		knownCode, known := e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "ann@x.io"})
		m.next(t)
		for _, email := range []string{"nobody@x.io", "not an email", ""} {
			code, out := e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": email})
			if code != knownCode || out["message"] != known["message"] {
				t.Fatalf("%q: %d %v differs from %d %v", email, code, out, knownCode, known)
			}
		}
		m.none(t)
	})
}

func TestResetEndpointsNotFoundWithoutMail(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		for _, path := range []string{"/api/auth/forgot-password", "/api/auth/reset-password"} {
			if code, _ := e.do("POST", path, "", map[string]any{"email": "a@x.io", "token": "t", "password": "brand new pass"}); code != 404 {
				t.Errorf("%s: %d", path, code)
			}
		}
	})
}

func insertPasswordless(t *testing.T, e *env, s *store.Store, email string) {
	t.Helper()
	rec, err := e.svc.Users.ForCreate(map[string]any{"email": email, "role_id": "user"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(ctx, UsersCollection, rec); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordlessUser(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		insertPasswordless(t, e, s, "plug@x.io")

		_, unknown := e.do("POST", "/api/auth/login", "", map[string]any{"email": "ghost@x.io", "password": "whatever pass"})
		for _, pw := range []string{"", "whatever pass", "orbit-dummy-password"} {
			code, out := e.do("POST", "/api/auth/login", "", map[string]any{"email": "plug@x.io", "password": pw})
			if code != 401 || out["error"] != unknown["error"] {
				t.Fatalf("login with %q: %d %v", pw, code, out)
			}
		}

		if code, out := e.do("POST", "/api/auth/register", "", map[string]any{"email": "new@x.io"}); code != 400 {
			t.Fatalf("register without password: %d %v", code, out)
		}

		if code, _ := e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "plug@x.io"}); code != 200 {
			t.Fatalf("forgot: %d", code)
		}
		token := tokenFrom(t, m.next(t))
		if code, out := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "first password"}); code != 200 {
			t.Fatalf("reset: %d %v", code, out)
		}
		if code, _ := e.do("POST", "/api/auth/login", "", map[string]any{"email": "plug@x.io", "password": "first password"}); code != 200 {
			t.Fatalf("login after reset: %d", code)
		}
	})
}
