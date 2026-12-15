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

var verifyLink = regexp.MustCompile(`http://app\.test/verify-email\?token=(\S+)`)

func verifyToken(t *testing.T, m mail.Message) string {
	t.Helper()
	g := verifyLink.FindStringSubmatch(m.Text)
	if g == nil {
		t.Fatalf("no verification link in %q", m.Text)
	}
	tok, err := url.QueryUnescape(g[1])
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func isVerified(e *env, access string) bool {
	e.t.Helper()
	_, me := e.do("GET", "/api/auth/me", access, nil)
	v, _ := me["verified"].(bool)
	return v
}

func TestRegistrationSendsVerificationMail(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("ann@x.io", "correct horse")
		access := str(reg, "access_token")
		if reg["user"].(map[string]any)["verified"] != false || isVerified(e, access) {
			t.Fatal("new user is verified")
		}
		msg := m.next(t)
		if msg.To != "ann@x.io" {
			t.Fatalf("mail to %q", msg.To)
		}
		token := verifyToken(t, msg)
		if code, out := e.do("POST", "/api/auth/verify", "", map[string]any{"token": token}); code != 200 {
			t.Fatalf("verify: %d %v", code, out)
		}
		if !isVerified(e, access) {
			t.Fatal("user not verified")
		}
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": token}); code != 400 {
			t.Fatalf("reuse: %d", code)
		}
	})
}

func TestRegistrationWithoutMailer(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		reg := e.register("ann@x.io", "correct horse")
		if code, _ := e.do("POST", "/api/auth/request-verification", str(reg, "access_token"), nil); code != 404 {
			t.Fatalf("request without mail: %d", code)
		}
	})
}

func TestRequestVerificationResends(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("ann@x.io", "correct horse")
		m.next(t)
		if code, _ := e.do("POST", "/api/auth/request-verification", "", nil); code != 401 {
			t.Fatalf("anonymous: %d", code)
		}
		access := str(reg, "access_token")
		if code, _ := e.do("POST", "/api/auth/request-verification", access, nil); code != 200 {
			t.Fatalf("request: %d", code)
		}
		token := verifyToken(t, m.next(t))
		e.do("POST", "/api/auth/verify", "", map[string]any{"token": token})
		if !isVerified(e, access) {
			t.Fatal("not verified")
		}
		e.do("POST", "/api/auth/request-verification", access, nil)
		m.none(t)
	})
}

func TestVerifyRejectsExpiredAndWrongPurposeTokens(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		reg := e.register("ann@x.io", "correct horse")
		access := str(reg, "access_token")
		token := verifyToken(t, m.next(t))

		e.do("POST", "/api/auth/forgot-password", "", map[string]any{"email": "ann@x.io"})
		reset := tokenFrom(t, m.next(t))
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": reset}); code != 400 {
			t.Fatalf("reset token: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/reset-password", "", map[string]any{"token": token, "password": "brand new pass"}); code != 400 {
			t.Fatalf("verify token as reset: %d", code)
		}
		if isVerified(e, access) {
			t.Fatal("verified by wrong token")
		}

		e.now = e.now.Add(24*time.Hour + time.Second)
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": token}); code != 400 {
			t.Fatalf("expired: %d", code)
		}
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": "garbage"}); code != 400 {
			t.Fatalf("unknown: %d", code)
		}
	})
}

func TestVerifiedLivesFor24Hours(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e, m := resetEnv(t, s)
		e.register("ann@x.io", "correct horse")
		token := verifyToken(t, m.next(t))
		e.now = e.now.Add(24*time.Hour - time.Minute)
		if code, _ := e.do("POST", "/api/auth/verify", "", map[string]any{"token": token}); code != 200 {
			t.Fatalf("verify: %d", code)
		}
	})
}

func TestRegisterCannotSetVerified(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnv(t, s)
		code, out := e.do("POST", "/api/auth/register", "", map[string]any{"email": "ann@x.io", "password": "correct horse", "verified": true})
		if code != 201 || out["user"].(map[string]any)["verified"] != false {
			t.Fatalf("register: %d %v", code, out)
		}
	})
}
