package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NikitaBerezhnyj/orbit"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestOnLoginReceivesProfileAndTokens(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		var user *orbit.User
		var profile Profile
		var tokens Tokens
		e.plugin.cfg.OnLogin = func(_ context.Context, u *orbit.User, p Profile, tk Tokens) error {
			user, profile, tokens = u, p, tk
			return nil
		}
		e.fake.profile = map[string]any{"sub": "42", "email": "hook@example.com", "email_verified": true}
		codeOf(t, e.login())
		if user == nil || user.Email != "hook@example.com" || profile["sub"] != "42" ||
			tokens != (Tokens{AccessToken: "provider-access", RefreshToken: "provider-refresh"}) {
			t.Fatalf("hook got %+v %v %+v", user, profile, tokens)
		}
	})
}

func TestOnLoginErrorRejectsLogin(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		e.plugin.cfg.OnLogin = func(context.Context, *orbit.User, Profile, Tokens) error {
			return errors.New("not allowed")
		}
		rec := e.login()
		if got := errorOf(rec); got != "login_rejected" {
			t.Fatalf("error %q: %d %s", got, rec.Code, rec.Header().Get("Location"))
		}
		if strings.Contains(rec.Header().Get("Location"), "code=") || strings.Contains(rec.Header().Get("Location"), "not+allowed") {
			t.Fatalf("location %s", rec.Header().Get("Location"))
		}
	})
}

func TestEndpointsUseAuthRateLimit(t *testing.T) {
	paths := map[string]func(e *env) *httptest.ResponseRecorder{
		"start":    func(e *env) *httptest.ResponseRecorder { return e.get(startPath(frontend)) },
		"callback": func(e *env) *httptest.ResponseRecorder { return e.get(callbackPath("x", "&code=c")) },
		"exchange": func(e *env) *httptest.ResponseRecorder {
			return e.post("/api/auth/oauth/exchange", map[string]string{"code": "x", "verifier": "y"}, "")
		},
	}
	for name, call := range paths {
		t.Run(name, func(t *testing.T) {
			storetest.EachURL(t, func(t *testing.T, dbURL string) {
				e := setup(t, dbURL, "http://localhost:8080", func(a *orbit.App) { a.RateLimit(orbit.RateLimitAuth, 2, time.Minute) })
				for i := 0; i < 2; i++ {
					if rec := call(e); rec.Code == http.StatusTooManyRequests {
						t.Fatalf("request %d limited too early", i+1)
					}
				}
				if rec := call(e); rec.Code != http.StatusTooManyRequests {
					t.Fatalf("third request: %d, want 429", rec.Code)
				}
			})
		})
	}
}
