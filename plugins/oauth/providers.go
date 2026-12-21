package oauth

import (
	"fmt"
	"net/url"
	"strings"
)

// Credentials are the client id and secret of the app registered with a provider.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// MicrosoftConfig configures Microsoft. Tenant is "common" when empty; use "organizations",
// "consumers" or a tenant id to restrict who can sign in.
type MicrosoftConfig struct {
	ClientID     string
	ClientSecret string
	Tenant       string
}

// GitLabConfig configures GitLab. BaseURL is https://gitlab.com when empty; set it for a self-hosted instance.
type GitLabConfig struct {
	ClientID     string
	ClientSecret string
	BaseURL      string
}

// Google signs users in with Google. The profile's email is verified when Google says so.
func Google(c Credentials) Provider {
	return Custom{
		Name: "google", ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL:     "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:    "https://oauth2.googleapis.com/token",
		UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes:      []string{"openid", "email", "profile"},
		normalize:   oidcProfile,
	}
}

// Microsoft signs users in with a Microsoft account. Microsoft does not vouch for the address in
// its profile, so the email is never treated as verified and never links to an existing user.
func Microsoft(c MicrosoftConfig) Provider {
	tenant := url.PathEscape(c.Tenant)
	if c.Tenant == "" {
		tenant = "common"
	}
	base := "https://login.microsoftonline.com/" + tenant + "/oauth2/v2.0/"
	return Custom{
		Name: "microsoft", ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL:     base + "authorize",
		TokenURL:    base + "token",
		UserInfoURL: "https://graph.microsoft.com/oidc/userinfo",
		Scopes:      []string{"openid", "email", "profile"},
		normalize: func(p Profile) Profile {
			p = oidcProfile(p)
			p["email_verified"] = false
			return p
		},
	}
}

// GitLab signs users in with GitLab.com or a self-hosted instance.
func GitLab(c GitLabConfig) Provider {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = "https://gitlab.com"
	}
	return Custom{
		Name: "gitlab", ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL:     base + "/oauth/authorize",
		TokenURL:    base + "/oauth/token",
		UserInfoURL: base + "/oauth/userinfo",
		Scopes:      []string{"openid", "email", "profile"},
		normalize:   oidcProfile,
	}
}

// Discord signs users in with Discord. Its email counts only when Discord marks it verified.
func Discord(c Credentials) Provider {
	return Custom{
		Name: "discord", ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL:     "https://discord.com/oauth2/authorize",
		TokenURL:    "https://discord.com/api/oauth2/token",
		UserInfoURL: "https://discord.com/api/users/@me",
		Scopes:      []string{"identify", "email"},
		normalize: func(p Profile) Profile {
			out := Profile{"id": p["id"], "email": p["email"], "email_verified": p["verified"] == true}
			name, _ := p["global_name"].(string)
			if name == "" {
				name, _ = p["username"].(string)
			}
			out["name"] = name
			id, _ := p["id"].(string)
			if hash, _ := p["avatar"].(string); hash != "" && id != "" {
				out["avatar"] = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", url.PathEscape(id), url.PathEscape(hash))
			}
			return out
		},
	}
}

// GitHub signs users in with a GitHub OAuth App or GitHub App. The email counts only when it is the
// account's primary address and GitHub has verified it; otherwise login ends with ?error=email_required.
func GitHub(c Credentials) Provider {
	return Custom{
		Name: "github", ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL:     "https://github.com/login/oauth/authorize",
		TokenURL:    "https://github.com/login/oauth/access_token",
		UserInfoURL: "https://api.github.com/user",
		Scopes:      []string{"read:user", "user:email"},
		normalize: func(p Profile) Profile {
			out := Profile{"id": p["id"], "email": nil, "email_verified": false, "avatar": p["avatar_url"]}
			name, _ := p["name"].(string)
			if name == "" {
				name, _ = p["login"].(string)
			}
			out["name"] = name
			return out
		},
		enrich: func(p Profile, userInfoURL string, get func(string, any) error) Profile {
			var emails []struct {
				Email    string `json:"email"`
				Primary  bool   `json:"primary"`
				Verified bool   `json:"verified"`
			}
			if err := get(userInfoURL+"/emails", &emails); err != nil {
				return p
			}
			for _, e := range emails {
				if e.Primary && e.Verified {
					p["email"], p["email_verified"] = e.Email, true
				}
			}
			return p
		},
	}
}

// oidcProfile maps OpenID Connect userinfo claims to the common profile keys.
func oidcProfile(p Profile) Profile {
	out := Profile{"id": p["sub"], "sub": p["sub"], "email": p["email"], "email_verified": p["email_verified"], "name": p["name"]}
	if pic, ok := p["picture"]; ok {
		out["avatar"] = pic
	}
	return out
}
