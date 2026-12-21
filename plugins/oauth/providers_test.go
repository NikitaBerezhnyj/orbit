package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeUserinfo(t *testing.T, path string, body map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readProfile(t *testing.T, prov Provider, userinfo string) Profile {
	t.Helper()
	c := prov.spec()
	c.UserInfoURL = userinfo
	p := New(Config{})
	prof, err := p.profile(context.Background(), c, Tokens{AccessToken: "tok"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return prof
}

func TestOIDCStyleProviders(t *testing.T) {
	claims := func(verified bool) map[string]any {
		return map[string]any{"sub": "u1", "email": "a@example.com", "email_verified": verified, "name": "Ann", "picture": "https://img/a.png"}
	}
	cases := []struct {
		name     string
		prov     Provider
		verified bool
		want     bool
	}{
		{"google verified", Google(Credentials{"id", "sec"}), true, true},
		{"google unverified", Google(Credentials{"id", "sec"}), false, false},
		{"gitlab verified", GitLab(GitLabConfig{ClientID: "id", ClientSecret: "sec"}), true, true},
		{"gitlab unverified", GitLab(GitLabConfig{ClientID: "id", ClientSecret: "sec"}), false, false},
		{"microsoft never verified", Microsoft(MicrosoftConfig{ClientID: "id", ClientSecret: "sec"}), true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := fakeUserinfo(t, "/ui", claims(c.verified))
			prof := readProfile(t, c.prov, srv.URL+"/ui")
			if prof.subject() != "u1" || prof["name"] != "Ann" || prof["avatar"] != "https://img/a.png" {
				t.Fatalf("profile = %v", prof)
			}
			email, ok := prof.email()
			if email != "a@example.com" || ok != c.want {
				t.Fatalf("email %q verified %v, want %v", email, ok, c.want)
			}
		})
	}
}

func TestDiscordProfile(t *testing.T) {
	body := map[string]any{"id": "123", "username": "ann", "global_name": "Ann D", "avatar": "abc", "email": "a@example.com", "verified": true}
	srv := fakeUserinfo(t, "/me", body)
	prof := readProfile(t, Discord(Credentials{"id", "sec"}), srv.URL+"/me")
	if prof.subject() != "123" || prof["name"] != "Ann D" || prof["avatar"] != "https://cdn.discordapp.com/avatars/123/abc.png" {
		t.Fatalf("profile = %v", prof)
	}
	if _, ok := prof.email(); !ok {
		t.Fatal("verified email not accepted")
	}

	body["verified"] = false
	body["global_name"] = nil
	body["avatar"] = nil
	prof = readProfile(t, Discord(Credentials{"id", "sec"}), srv.URL+"/me")
	if _, ok := prof.email(); ok {
		t.Fatal("unverified email accepted")
	}
	if prof["name"] != "ann" || prof["avatar"] != nil {
		t.Fatalf("fallbacks: %v", prof)
	}

	delete(body, "verified")
	prof = readProfile(t, Discord(Credentials{"id", "sec"}), srv.URL+"/me")
	if _, ok := prof.email(); ok {
		t.Fatal("email without verified flag accepted")
	}
}

func TestMicrosoftTenant(t *testing.T) {
	def := Microsoft(MicrosoftConfig{ClientID: "id", ClientSecret: "sec"}).spec()
	if !strings.HasPrefix(def.AuthURL, "https://login.microsoftonline.com/common/oauth2/v2.0/") || !strings.Contains(def.TokenURL, "/common/") {
		t.Fatalf("default tenant: %s %s", def.AuthURL, def.TokenURL)
	}
	t1 := Microsoft(MicrosoftConfig{ClientID: "id", ClientSecret: "sec", Tenant: "contoso.onmicrosoft.com"}).spec()
	if !strings.Contains(t1.AuthURL, "/contoso.onmicrosoft.com/") || !strings.Contains(t1.TokenURL, "/contoso.onmicrosoft.com/") {
		t.Fatalf("tenant: %s %s", t1.AuthURL, t1.TokenURL)
	}
}

func TestGitLabBaseURL(t *testing.T) {
	srv := fakeUserinfo(t, "/oauth/userinfo", map[string]any{"sub": "7", "email": "a@example.com", "email_verified": true})
	c := GitLab(GitLabConfig{ClientID: "id", ClientSecret: "sec", BaseURL: srv.URL + "/"}).spec()
	if c.AuthURL != srv.URL+"/oauth/authorize" || c.TokenURL != srv.URL+"/oauth/token" || c.UserInfoURL != srv.URL+"/oauth/userinfo" {
		t.Fatalf("urls: %+v", c)
	}
	prof, err := New(Config{}).profile(context.Background(), c, Tokens{AccessToken: "tok"}, "")
	if err != nil || prof.subject() != "7" {
		t.Fatalf("profile %v, err %v", prof, err)
	}
	if d := GitLab(GitLabConfig{}).spec(); d.AuthURL != "https://gitlab.com/oauth/authorize" {
		t.Fatalf("default: %s", d.AuthURL)
	}
}

func githubServer(t *testing.T, user map[string]any, emails any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			json.NewEncoder(w).Encode(user)
		case "/user/emails":
			json.NewEncoder(w).Encode(emails)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGitHubProfile(t *testing.T) {
	user := func(email any) map[string]any {
		return map[string]any{"id": 42, "login": "ann", "name": nil, "email": email, "avatar_url": "https://img/a.png"}
	}
	list := func(primary, verified bool) []map[string]any {
		return []map[string]any{
			{"email": "other@example.com", "primary": false, "verified": true},
			{"email": "Ann@Example.com", "primary": primary, "verified": verified},
		}
	}
	cases := []struct {
		name      string
		user      map[string]any
		emails    any
		want      string
		wantValid bool
	}{
		{"public email", user("ann@example.com"), list(true, true), "ann@example.com", true},
		{"private email", user(nil), list(true, true), "ann@example.com", true},
		{"unverified primary", user(nil), list(true, false), "", false},
		{"no verified email", user(nil), []map[string]any{{"email": "x@example.com", "primary": false, "verified": true}}, "", false},
		{"emails unavailable", user(nil), map[string]any{"message": "Not Found"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := githubServer(t, c.user, c.emails)
			prof := readProfile(t, GitHub(Credentials{"id", "sec"}), srv.URL+"/user")
			if prof.subject() != "42" || prof["name"] != "ann" || prof["avatar"] != "https://img/a.png" {
				t.Fatalf("profile = %v", prof)
			}
			email, ok := prof.email()
			if email != c.want || ok != c.wantValid {
				t.Fatalf("email %q verified %v, want %q %v", email, ok, c.want, c.wantValid)
			}
		})
	}
}
