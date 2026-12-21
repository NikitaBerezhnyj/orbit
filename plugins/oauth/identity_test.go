package oauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
)

const verifierForChallenge = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func challengeOf(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// login runs a whole flow with the fake provider's current profile and returns the callback response.
func (e *env) login() *httptest.ResponseRecorder {
	e.t.Helper()
	state, cookie, _ := e.begin()
	return e.get(callbackPath(state, "&code=c"), cookie)
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if rec.Code != http.StatusFound || loc.Query().Get("code") == "" {
		t.Fatalf("no code: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	return loc.Query().Get("code")
}

func errorOf(rec *httptest.ResponseRecorder) string {
	loc, _ := url.Parse(rec.Header().Get("Location"))
	return loc.Query().Get("error")
}

func (e *env) post(path string, body any, token string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// exchange completes a login with the verifier that matches the challenge the flow used.
func (e *env) exchange(code string) *httptest.ResponseRecorder {
	return e.post("/api/auth/oauth/exchange", map[string]string{"code": code, "verifier": verifierForChallenge}, "")
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return m
}

func (e *env) user(email string) *orbit.User {
	e.t.Helper()
	u, err := e.plugin.app.Auth().FindUser(context.Background(), "email", email)
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

func TestChallengeConstantMatchesVerifier(t *testing.T) {
	if challengeOf(verifierForChallenge) != challenge {
		t.Fatal("test constants out of sync")
	}
}

func TestNewUser(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		e.fake.profile = map[string]any{"sub": "42", "email": "New@Example.com", "email_verified": true, "name": "Ann"}
		rec := e.exchange(codeOf(t, e.login()))
		if rec.Code != 200 {
			t.Fatalf("exchange: %d %s", rec.Code, rec.Body)
		}
		out := decode(t, rec)
		oa := out["oauth"].(map[string]any)
		if oa["provider"] != "fake" || oa["isNew"] != true || oa["profile"].(map[string]any)["name"] != "Ann" {
			t.Fatalf("oauth %v", oa)
		}
		user := out["user"].(map[string]any)
		if user["email"] != "new@example.com" || user["verified"] != true || user["role_id"] != "user" || user["name"] != "Ann" || out["access_token"] == "" || out["refresh_token"] == "" {
			t.Fatalf("response %v", out)
		}
		if _, leaked := user["password"]; leaked {
			t.Fatal("password in response")
		}
	})
}

func TestReturningUserKeepsIdentityNotEmail(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		first := decode(t, e.exchange(codeOf(t, e.login())))
		e.fake.profile = map[string]any{"sub": "42", "email": "changed@example.com", "email_verified": false}
		rec := e.exchange(codeOf(t, e.login()))
		out := decode(t, rec)
		if rec.Code != 200 || out["oauth"].(map[string]any)["isNew"] != false ||
			out["user"].(map[string]any)["id"] != first["user"].(map[string]any)["id"] {
			t.Fatalf("returning: %d %s", rec.Code, rec.Body)
		}
	})
}

func TestLinkByVerifiedEmail(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		existing, err := e.plugin.app.Auth().CreateUser(context.Background(), map[string]any{"email": "a@example.com"})
		if err != nil {
			t.Fatal(err)
		}
		out := decode(t, e.exchange(codeOf(t, e.login())))
		if out["user"].(map[string]any)["id"] != existing.ID || out["oauth"].(map[string]any)["isNew"] != false {
			t.Fatalf("not linked: %v", out)
		}
	})
}

func TestUnverifiedEmailNeverLinks(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		if _, err := e.plugin.app.Auth().CreateUser(context.Background(), map[string]any{"email": "a@example.com"}); err != nil {
			t.Fatal(err)
		}
		e.fake.profile = map[string]any{"sub": "42", "email": "a@example.com"}
		rec := e.login()
		if errorOf(rec) != "email_taken" || strings.Contains(rec.Header().Get("Location"), "code=") {
			t.Fatalf("taken: %s", rec.Header().Get("Location"))
		}
		e.fake.profile = map[string]any{"sub": "43", "email": "b@example.com", "email_verified": false}
		out := decode(t, e.exchange(codeOf(t, e.login())))
		if out["user"].(map[string]any)["verified"] != false || out["oauth"].(map[string]any)["isNew"] != true {
			t.Fatalf("unverified new user: %v", out)
		}
		if e.user("b@example.com").Verified {
			t.Fatal("must stay unverified")
		}
	})
}

func TestMissingEmail(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		for _, p := range []map[string]any{{"sub": "1"}, {"sub": "1", "email": ""}, {"sub": "1", "email": "not-an-email", "email_verified": true}} {
			e.fake.profile = p
			if got := errorOf(e.login()); got != "email_required" {
				t.Errorf("%v: %q", p, got)
			}
		}
	})
}

func TestCodeRejections(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		bad := func(name string, rec *httptest.ResponseRecorder) string {
			t.Helper()
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s: %d", name, rec.Code)
			}
			return rec.Body.String()
		}
		code := codeOf(t, e.login())
		if rec := e.exchange(code); rec.Code != 200 {
			t.Fatalf("first use: %d", rec.Code)
		}
		reused := bad("reused", e.exchange(code))

		wrong := codeOf(t, e.login())
		w := bad("wrong verifier", e.post("/api/auth/oauth/exchange", map[string]string{"code": wrong, "verifier": "nope"}, ""))
		bad("burned by wrong verifier", e.exchange(wrong))

		expired := codeOf(t, e.login())
		e.plugin.now = func() time.Time { return time.Now().Add(codeTTL + time.Second) }
		x := bad("expired", e.exchange(expired))
		e.plugin.now = time.Now

		u := bad("unknown", e.exchange("nonsense"))
		bad("empty", e.post("/api/auth/oauth/exchange", map[string]string{}, ""))
		if reused != w || w != x || x != u {
			t.Fatalf("failures differ: %q %q %q %q", reused, w, x, u)
		}
	})
}

func TestSessionRefreshesAndPersists(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		out := decode(t, e.exchange(codeOf(t, e.login())))
		refresh := out["refresh_token"].(string)
		rec := e.post("/api/auth/refresh", map[string]string{"refresh_token": refresh}, "")
		if rec.Code != 200 {
			t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
		}
		next := decode(t, rec)
		if next["refresh_token"] == refresh || next["access_token"] == "" {
			t.Fatalf("not rotated: %v", next)
		}
		if rec := e.post("/api/auth/refresh", map[string]string{"refresh_token": refresh}, ""); rec.Code != 401 {
			t.Fatalf("reused refresh token: %d", rec.Code)
		}
		if rec := e.post("/api/auth/refresh", map[string]string{"refresh_token": next["refresh_token"].(string)}, ""); rec.Code != 401 {
			t.Fatalf("session must end after reuse: %d", rec.Code)
		}
	})
}

func TestAccessTokenWorks(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		out := decode(t, e.exchange(codeOf(t, e.login())))
		rec := e.post("/api/auth/logout", map[string]string{"refresh_token": out["refresh_token"].(string)}, out["access_token"].(string))
		if rec.Code >= 300 {
			t.Fatalf("access token rejected: %d %s", rec.Code, rec.Body)
		}
	})
}

