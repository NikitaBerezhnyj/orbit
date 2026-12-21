package oauth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func (e *env) request(method, path, token string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// loginToken signs in through the fake provider and returns the access token.
func (e *env) loginToken() string {
	e.t.Helper()
	return decode(e.t, e.exchange(codeOf(e.t, e.login())))["access_token"].(string)
}

// linkWith links the fake provider identity to the user behind token and returns the callback response.
func (e *env) linkWith(token string) *httptest.ResponseRecorder { return e.linkProvider("fake", token) }

func (e *env) linkProvider(name, token string) *httptest.ResponseRecorder {
	e.t.Helper()
	rec := e.request("GET", strings.Replace(startPath(frontend), "/fake", "/"+name, 1)+"&link=1", token)
	if rec.Code != 200 {
		e.t.Fatalf("link start: %d %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(decode(e.t, rec)["url"].(string))
	if err != nil {
		e.t.Fatal(err)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == cookieName {
			cookie = c
		}
	}
	return e.get(strings.Replace(callbackPath(loc.Query().Get("state"), "&code=c"), "/fake/", "/"+name+"/", 1), cookie)
}

func (e *env) identities(token string) []any {
	e.t.Helper()
	rec := e.request("GET", "/api/auth/oauth/identities", token)
	if rec.Code != 200 {
		e.t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	return decode(e.t, rec)["identities"].([]any)
}

func (e *env) passwordUser(email string) string {
	e.t.Helper()
	body := map[string]string{"email": email, "password": "password123"}
	if rec := e.post("/api/auth/register", body, ""); rec.Code >= 300 {
		e.t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	rec := e.post("/api/auth/login", body, "")
	if rec.Code != 200 {
		e.t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return decode(e.t, rec)["access_token"].(string)
}

func TestListIdentities(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		token := e.loginToken()
		ids := e.identities(token)
		if len(ids) != 1 {
			t.Fatalf("identities %v", ids)
		}
		id := ids[0].(map[string]any)
		if id["provider"] != "fake" || id["email"] != "a@example.com" || len(id) != 3 {
			t.Fatalf("identity %v", id)
		}
		if rec := e.request("GET", "/api/auth/oauth/identities", ""); rec.Code != 401 {
			t.Fatalf("anonymous: %d", rec.Code)
		}
	})
}

func TestLinkRequiresLogin(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		if rec := e.request("GET", startPath(frontend)+"&link=1", ""); rec.Code != 401 {
			t.Fatalf("anonymous link: %d", rec.Code)
		}
	})
}

func TestLinkIdentity(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		token := e.passwordUser("p@example.com")
		if n := len(e.identities(token)); n != 0 {
			t.Fatalf("identities before: %d", n)
		}
		rec := e.linkWith(token)
		loc, _ := url.Parse(rec.Header().Get("Location"))
		if rec.Code != 302 || loc.Query().Get("linked") != "fake" || loc.Query().Get("code") != "" {
			t.Fatalf("link: %d %s", rec.Code, rec.Header().Get("Location"))
		}
		if n := len(e.identities(token)); n != 1 {
			t.Fatalf("identities after: %d", n)
		}
		// the linked identity now logs in as the password user, whatever email the provider reports
		out := decode(t, e.exchange(codeOf(t, e.login())))
		if out["user"].(map[string]any)["email"] != "p@example.com" || out["oauth"].(map[string]any)["isNew"] != false {
			t.Fatalf("login via linked identity: %v", out)
		}
		if rec := e.linkWith(token); errorOf(rec) != "" || rec.Code != 302 {
			t.Fatalf("relinking the same identity: %s", rec.Header().Get("Location"))
		}
	})
}

func TestLinkIdentityOwnedByAnother(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		e.loginToken()
		token := e.passwordUser("p@example.com")
		if got := errorOf(e.linkWith(token)); got != "identity_taken" {
			t.Fatalf("error %q", got)
		}
		if n := len(e.identities(token)); n != 0 {
			t.Fatalf("identities: %d", n)
		}
	})
}

func TestLinkSecondIdentityOfProvider(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		token := e.loginToken()
		e.fake.profile = map[string]any{"sub": "99", "email": "other@example.com", "email_verified": true}
		if got := errorOf(e.linkWith(token)); got != "already_linked" {
			t.Fatalf("error %q", got)
		}
	})
}

func TestUnlink(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		token := e.loginToken()
		if rec := e.request("DELETE", "/api/auth/oauth/identities/fake", ""); rec.Code != 401 {
			t.Fatalf("anonymous: %d", rec.Code)
		}
		if rec := e.request("DELETE", "/api/auth/oauth/identities/github", token); rec.Code != 404 {
			t.Fatalf("not linked: %d", rec.Code)
		}
		// the OAuth-only user has no password and no other identity
		if rec := e.request("DELETE", "/api/auth/oauth/identities/fake", token); rec.Code != 409 {
			t.Fatalf("last method without password: %d", rec.Code)
		}
		if n := len(e.identities(token)); n != 1 {
			t.Fatalf("identity must stay: %d", n)
		}
	})
}

func TestUnlinkWithPassword(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		token := e.passwordUser("p@example.com")
		if got := errorOf(e.linkWith(token)); got != "" {
			t.Fatal(got)
		}
		if rec := e.request("DELETE", "/api/auth/oauth/identities/fake", token); rec.Code != 204 {
			t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
		}
		if n := len(e.identities(token)); n != 0 {
			t.Fatalf("identities: %d", n)
		}
	})
}

func TestUnlinkWithAnotherIdentity(t *testing.T) {
	each(t, func(t *testing.T, e *env) {
		other := Custom{
			Name: "second", ClientID: "c", ClientSecret: "s",
			AuthURL: e.fake.URL + "/auth", TokenURL: e.fake.URL + "/token", UserInfoURL: e.fake.URL + "/userinfo",
		}
		e.plugin.providers["second"] = other
		token := e.loginToken()
		e.fake.profile = map[string]any{"sub": "7", "email": "a@example.com", "email_verified": true}
		if got := errorOf(e.linkProvider("second", token)); got != "" {
			t.Fatal(got)
		}
		if rec := e.request("DELETE", "/api/auth/oauth/identities/fake", token); rec.Code != 204 {
			t.Fatalf("unlink with another identity left: %d %s", rec.Code, rec.Body)
		}
		if rec := e.request("DELETE", "/api/auth/oauth/identities/second", token); rec.Code != 409 {
			t.Fatalf("last one: %d", rec.Code)
		}
	})
}
