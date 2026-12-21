package oauth

import (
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
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

const (
	frontend  = "https://app.example/login"
	challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

type fakeProvider struct {
	*httptest.Server
	tokenForm      url.Values
	tokenStatus    int
	userinfoStatus int
	profile        map[string]any
	idToken        string
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	f := &fakeProvider{tokenStatus: 200, userinfoStatus: 200, profile: map[string]any{"sub": "42", "email": "a@example.com", "email_verified": true}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.tokenForm = r.PostForm
		if f.tokenStatus != 200 {
			http.Error(w, "bad", f.tokenStatus)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": "provider-access", "refresh_token": "provider-refresh", "token_type": "bearer", "id_token": f.idToken})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer provider-access" || f.userinfoStatus != 200 {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(f.profile)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

type env struct {
	t       *testing.T
	h       http.Handler
	plugin  *Plugin
	fake    *fakeProvider
	appURL  string
	profile Profile
}

func setup(t *testing.T, dbURL, appURL string, opts ...func(*orbit.App)) *env {
	t.Helper()
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("DB_URL", dbURL)
	t.Setenv("APP_URL", appURL)
	fake := newFakeProvider(t)
	app, err := orbit.New()
	if err != nil {
		t.Fatal(err)
	}
	app.Roles("user")
	app.DefaultRole("user")
	app.RateLimit(orbit.RateLimitAuth, 0, 0)
	for _, o := range opts {
		o(app)
	}
	app.UserFields(orbit.Fields{"name": orbit.String()})
	e := &env{t: t, fake: fake, appURL: appURL}
	e.plugin = New(Config{
		RedirectURLs: []string{frontend},
		Providers: []Provider{Custom{
			Name: "fake", ClientID: "client-id", ClientSecret: "client-secret",
			AuthURL: fake.URL + "/auth", TokenURL: fake.URL + "/token", UserInfoURL: fake.URL + "/userinfo",
			Scopes: []string{"openid", "email"},
			Map: func(p Profile) map[string]any {
				n, _ := p["name"].(string)
				return map[string]any{"name": n}
			},
		}},
	})
	app.Use(e.plugin)
	stop, err := app.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	e.h = app.Handler()
	return e
}

func (e *env) get(path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func startPath(redirect string) string {
	return "/api/auth/oauth/fake?redirect=" + url.QueryEscape(redirect) + "&challenge=" + challenge
}

// begin starts a flow and returns the state sent to the provider and the binding cookie.
func (e *env) begin() (state string, cookie *http.Cookie, loc *url.URL) {
	e.t.Helper()
	rec := e.get(startPath(frontend))
	if rec.Code != http.StatusFound {
		e.t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		e.t.Fatal(err)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			cookie = c
		}
	}
	if cookie == nil {
		e.t.Fatal("no binding cookie")
	}
	return loc.Query().Get("state"), cookie, loc
}

func callbackPath(state string, extra string) string {
	return "/api/auth/oauth/fake/callback?state=" + url.QueryEscape(state) + extra
}

func each(t *testing.T, fn func(t *testing.T, e *env)) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		fn(t, setup(t, dbURL, "http://localhost:8080"))
	})
}

func TestFullRedirect(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, cookie, loc := e.begin()
		if !strings.HasPrefix(loc.String(), e.fake.URL+"/auth?") {
			t.Fatalf("location %s", loc)
		}
		q := loc.Query()
		if q.Get("redirect_uri") != "http://localhost:8080/api/auth/oauth/fake/callback" ||
			q.Get("client_id") != "client-id" || q.Get("response_type") != "code" ||
			q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" ||
			q.Get("scope") != "openid email" || state == "" {
			t.Fatalf("query %v", q)
		}
		if strings.Contains(loc.String(), "client-secret") {
			t.Fatal("secret in the authorization URL")
		}
		if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure {
			t.Fatalf("cookie %+v", cookie)
		}
		rec := e.get(callbackPath(state, "&code=the-code"), cookie)
		if rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), frontend+"?code=") {
			t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
		}
		if e.fake.tokenForm.Get("code") != "the-code" || e.fake.tokenForm.Get("client_secret") != "client-secret" ||
			e.fake.tokenForm.Get("redirect_uri") != q.Get("redirect_uri") {
			t.Fatalf("token request %v", e.fake.tokenForm)
		}
	})
}

func TestPKCEVerifierReachesTokenEndpoint(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, cookie, loc := e.begin()
		e.get(callbackPath(state, "&code=c"), cookie)
		verifier := e.fake.tokenForm.Get("code_verifier")
		if verifier == "" {
			t.Fatal("no verifier sent")
		}
		sum := sha256.Sum256([]byte(verifier))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != loc.Query().Get("code_challenge") {
			t.Fatal("verifier does not match the challenge sent to the provider")
		}
	})
}

func TestSecureCookieOffLocalhostOnly(t *testing.T) {
	storetest.EachURL(t, func(t *testing.T, dbURL string) {
		e := setup(t, dbURL, "https://orbit.example.com")
		_, cookie, _ := e.begin()
		if !cookie.Secure {
			t.Fatal("cookie must be Secure on https")
		}
	})
}

func TestUnlistedRedirectAndChallenge(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		for _, redirect := range []string{"https://evil.example/", frontend + "/", frontend + "?a=1", "", "//evil.example"} {
			if rec := e.get(startPath(redirect)); rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
				t.Errorf("redirect %q: %d", redirect, rec.Code)
			}
		}
		for _, ch := range []string{"", "short", challenge + "x"} {
			rec := e.get("/api/auth/oauth/fake?redirect=" + url.QueryEscape(frontend) + "&challenge=" + ch)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("challenge %q: %d", ch, rec.Code)
			}
		}
		if rec := e.get("/api/auth/oauth/nope?redirect=" + url.QueryEscape(frontend) + "&challenge=" + challenge); rec.Code != http.StatusNotFound {
			t.Errorf("unknown provider: %d", rec.Code)
		}
	})
}

func TestStateIsSingleUse(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, cookie, _ := e.begin()
		if rec := e.get(callbackPath(state, "&code=c"), cookie); rec.Code != http.StatusFound {
			t.Fatalf("first: %d", rec.Code)
		}
		if rec := e.get(callbackPath(state, "&code=c"), cookie); rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
			t.Fatalf("reuse: %d", rec.Code)
		}
	})
}

func TestTamperedOrMissingState(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, cookie, _ := e.begin()
		for _, s := range []string{"", "x", state + "x", strings.ToUpper(state)} {
			if rec := e.get(callbackPath(s, "&code=c"), cookie); rec.Code != http.StatusBadRequest {
				t.Errorf("state %q: %d", s, rec.Code)
			}
		}
		if e.fake.tokenForm != nil {
			t.Fatal("token endpoint was called")
		}
		if rec := e.get(callbackPath(state, "&code=c"), cookie); rec.Code != http.StatusFound {
			t.Fatalf("real state must still work after failed guesses: %d", rec.Code)
		}
	})
}

func TestExpiredState(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, cookie, _ := e.begin()
		e.plugin.now = func() time.Time { return time.Now().Add(stateTTL + time.Second) }
		if rec := e.get(callbackPath(state, "&code=c"), cookie); rec.Code != http.StatusBadRequest {
			t.Fatalf("expired: %d", rec.Code)
		}
		if e.fake.tokenForm != nil {
			t.Fatal("token endpoint was called")
		}
	})
}

func TestCookieFromAnotherBrowser(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		state, _, _ := e.begin()
		_, otherCookie, _ := e.begin()
		for name, cookies := range map[string][]*http.Cookie{"none": nil, "other": {otherCookie}} {
			state, _, _ := e.begin()
			if rec := e.get(callbackPath(state, "&code=c"), cookies...); rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
				t.Errorf("%s: %d", name, rec.Code)
			}
		}
		if rec := e.get(callbackPath(state, "&code=c"), otherCookie); rec.Code != http.StatusBadRequest {
			t.Errorf("other browser's cookie: %d", rec.Code)
		}
		if e.fake.tokenForm != nil {
			t.Fatal("token endpoint was called")
		}
	})
}

func TestProviderErrors(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		cases := []struct {
			name, extra, want string
			setup             func()
		}{
			{"denied", "&error=access_denied&error_description=secret-detail", "access_denied", nil},
			{"other error", "&error=server_error", "provider_error", nil},
			{"no code", "", "provider_error", nil},
			{"token endpoint fails", "&code=c", "exchange_failed", func() { e.fake.tokenStatus = 500 }},
			{"userinfo fails", "&code=c", "profile_failed", func() { e.fake.userinfoStatus = 500 }},
		}
		for _, c := range cases {
			e.fake.tokenStatus, e.fake.userinfoStatus = 200, 200
			if c.setup != nil {
				c.setup()
			}
			state, cookie, _ := e.begin()
			rec := e.get(callbackPath(state, c.extra), cookie)
			loc, _ := url.Parse(rec.Header().Get("Location"))
			if rec.Code != http.StatusFound || loc.Scheme+"://"+loc.Host+loc.Path != frontend || loc.Query().Get("error") != c.want {
				t.Errorf("%s: %d %s", c.name, rec.Code, rec.Header().Get("Location"))
			}
			if strings.Contains(loc.String(), "secret") {
				t.Errorf("%s: provider detail leaked into the URL", c.name)
			}
		}
	})
}

func TestInstallValidation(t *testing.T) {
	good := Custom{Name: "p", ClientID: "i", ClientSecret: "s", AuthURL: "https://a/x", TokenURL: "https://a/t", UserInfoURL: "https://a/u"}
	bad := good
	bad.Name = "Bad Name"
	noSecret := good
	noSecret.ClientSecret = ""
	for name, cfg := range map[string]Config{
		"no redirect":    {Providers: []Provider{good}},
		"relative":       {RedirectURLs: []string{"/home"}, Providers: []Provider{good}},
		"no providers":   {RedirectURLs: []string{frontend}},
		"bad name":       {RedirectURLs: []string{frontend}, Providers: []Provider{bad}},
		"missing secret": {RedirectURLs: []string{frontend}, Providers: []Provider{noSecret}},
		"duplicate":      {RedirectURLs: []string{frontend}, Providers: []Provider{good, good}},
	} {
		if err := New(cfg).Install(nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
